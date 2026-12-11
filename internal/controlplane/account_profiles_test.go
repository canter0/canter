package controlplane

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestAccountProfileValidation(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"short username", `{"username":"ab"}`},
		{"username punctuation", `{"username":"my.name"}`},
		{"reserved", `{"username":"SUPPORT"}`},
		{"nickname control", `{"nickname":"one\u0000two"}`},
		{"status newline", `{"status":"one\ntwo"}`},
		{"unknown presence", `{"presence":"busy"}`},
		{"long bio", `{"bio":"` + strings.Repeat("a", 281) + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var patch accountProfilePatch
			if err := json.Unmarshal([]byte(tc.body), &patch); err != nil {
				t.Fatal(err)
			}
			if err := validateAccountProfile(&patch); err == nil {
				t.Fatal("invalid profile accepted")
			}
		})
	}
	var patch accountProfilePatch
	_ = json.Unmarshal([]byte(`{"nickname":" Friends ","username":" My_Name ","bio":"Hello\nthere","status":"🎧 Making things"}`), &patch)
	if err := validateAccountProfile(&patch); err != nil || *patch.Username != "my_name" || *patch.Nickname != "Friends" {
		t.Fatalf("valid normalization failed: %+v %v", patch, err)
	}
}

func TestAccountProfilePersistenceIsolationAndAvatar(t *testing.T) {
	fixture, _ := superSandboxFixture(t)
	s := fixture.service.Store
	ctx := context.Background()
	first, _, token, err := s.Signup(ctx, "profile-one@example.test", "correct horse battery staple", "", false)
	if err != nil {
		t.Fatal(err)
	}
	other, _, otherToken, err := s.Signup(ctx, "profile-two@example.test", "correct horse battery staple", "", false)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHTTPServer(&Service{Store: s}, HTTPConfig{PublicURL: "http://canter.test"})
	request := func(method, path, session, origin, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://canter.test/v1"+path, strings.NewReader(body))
		if session != "" {
			r.AddCookie(&http.Cookie{Name: "canter_session", Value: session})
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	patch := func(session, body string) *httptest.ResponseRecorder {
		return request(http.MethodPatch, "/me/profile", session, "http://canter.test", body)
	}
	requireStatus(t, request(http.MethodGet, "/me/profile", "", "", ""), http.StatusUnauthorized)
	requireStatus(t, request(http.MethodGet, "/me/profile/avatar", "", "", ""), http.StatusUnauthorized)
	requireStatus(t, request(http.MethodPatch, "/me/profile", token, "https://elsewhere.test", `{"nickname":"No"}`), http.StatusForbidden)
	requireStatus(t, request(http.MethodPatch, "/me/profile", token, "", `{"nickname":"No"}`), http.StatusForbidden)
	requireStatus(t, patch(token, `{"nickname":"Maya","username":"Maya_123","bio":"Building with friends","status":"🎧 Around","presence":"away"}`), http.StatusOK)
	requireStatus(t, patch(otherToken, `{"username":"MAYA_123","nickname":"Should not save"}`), http.StatusConflict)
	if p, err := s.accountProfile(ctx, other.ID); err != nil || p.Nickname != "" {
		t.Fatalf("conflicting update was not atomic: %+v %v", p, err)
	}
	requireStatus(t, patch(token, `{"presence":"dnd"}`), http.StatusOK)
	profile, err := s.accountProfile(ctx, first.ID)
	if err != nil || profile.Nickname != "Maya" || profile.Username != "maya_123" || profile.Status != "🎧 Around" || profile.Presence != "dnd" {
		t.Fatalf("partial update lost profile fields: %+v %v", profile, err)
	}
	requireStatus(t, patch(token, `{"accountId":"`+other.ID+`","bio":"No"}`), http.StatusBadRequest)
	requireStatus(t, request(http.MethodGet, "/me/profile/"+other.ID, token, "", ""), http.StatusNotFound)
	me := request(http.MethodGet, "/me", token, "", "")
	requireStatus(t, me, http.StatusOK)
	var response struct{ Account Account }
	if err := json.Unmarshal(me.Body.Bytes(), &response); err != nil || response.Account.Profile == nil || response.Account.Profile.Username != "maya_123" {
		t.Fatalf("/me omitted persisted profile: %s %v", me.Body.String(), err)
	}

	img := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	img.Set(40, 20, color.NRGBA{R: 90, G: 180, B: 120, A: 255})
	var picture bytes.Buffer
	if err := png.Encode(&picture, img); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"avatarData": base64.StdEncoding.EncodeToString(picture.Bytes())})
	requireStatus(t, patch(token, string(body)), http.StatusOK)
	photo := request(http.MethodGet, "/me/profile/avatar", token, "", "")
	requireStatus(t, photo, http.StatusOK)
	cfg, format, err := image.DecodeConfig(bytes.NewReader(photo.Body.Bytes()))
	if err != nil || format != "png" || cfg.Width != 256 || cfg.Height != 256 || photo.Header().Get("X-Content-Type-Options") != "nosniff" || photo.Header().Get("Content-Type") != "image/png" || !strings.Contains(photo.Header().Get("Cache-Control"), "private") {
		t.Fatalf("unsafe or unnormalized photo: %+v %s %v", cfg, photo.Header(), err)
	}
	r := httptest.NewRequest(http.MethodGet, "http://canter.test/v1/me/profile/avatar", nil)
	r.AddCookie(&http.Cookie{Name: "canter_session", Value: token})
	r.Header.Set("If-None-Match", photo.Header().Get("ETag"))
	cached := httptest.NewRecorder()
	h.ServeHTTP(cached, r)
	requireStatus(t, cached, http.StatusNotModified)
	requireStatus(t, request(http.MethodGet, "/me/profile/avatar", otherToken, "", ""), http.StatusNotFound)
	requireStatus(t, patch(token, `{"nickname":"Wrong","avatarData":"PHN2Zz4="}`), http.StatusBadRequest)
	profile, err = s.accountProfile(ctx, first.ID)
	if err != nil || profile.Nickname != "Maya" || profile.AvatarVersion == "" {
		t.Fatalf("invalid photo changed profile: %+v %v", profile, err)
	}
	requireStatus(t, patch(token, `{"avatarData":""}`), http.StatusOK)
	requireStatus(t, request(http.MethodGet, "/me/profile/avatar", token, "", ""), http.StatusNotFound)

	// Independent writers must not both claim the same case-insensitive handle.
	start := make(chan struct{})
	results := make(chan int, 2)
	var wg sync.WaitGroup
	for _, session := range []string{token, otherToken} {
		wg.Add(1)
		go func(session string) {
			defer wg.Done()
			<-start
			results <- patch(session, `{"username":"shared_handle"}`).Code
		}(session)
	}
	close(start)
	wg.Wait()
	close(results)
	counts := map[int]int{}
	for status := range results {
		counts[status]++
	}
	if counts[http.StatusOK] != 1 || counts[http.StatusConflict] != 1 {
		t.Fatalf("username race accepted duplicate or failed incorrectly: %v", counts)
	}
}
