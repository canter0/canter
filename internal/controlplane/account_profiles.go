package controlplane

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type AccountProfile struct {
	Nickname      string `json:"nickname"`
	Username      string `json:"username"`
	Bio           string `json:"bio"`
	Status        string `json:"status"`
	Presence      string `json:"presence"`
	AvatarVersion string `json:"avatarVersion"`
}

type accountProfilePatch struct {
	Nickname   *string `json:"nickname"`
	Username   *string `json:"username"`
	Bio        *string `json:"bio"`
	Status     *string `json:"status"`
	Presence   *string `json:"presence"`
	AvatarData *string `json:"avatarData"`
}

var profileUsername = regexp.MustCompile(`^[a-z0-9][a-z0-9_]{2,31}$`)
var errUsernameTaken = errors.New("That username is already taken. Choose another.")

func validateAccountProfile(p *accountProfilePatch) error {
	for _, field := range []struct {
		value *string
		name  string
		limit int
		lines bool
	}{{p.Nickname, "Nickname", 64, false}, {p.Bio, "Bio", 280, true}, {p.Status, "Status", 80, false}} {
		if field.value == nil {
			continue
		}
		*field.value = strings.TrimSpace(*field.value)
		if utf8.RuneCountInString(*field.value) > field.limit {
			return fmt.Errorf("%s must be %d characters or fewer.", field.name, field.limit)
		}
		for _, r := range *field.value {
			if unicode.IsControl(r) && !(field.lines && r == '\n') {
				return fmt.Errorf("%s contains unsupported control characters.", field.name)
			}
		}
	}
	if p.Username != nil {
		*p.Username = strings.ToLower(strings.TrimSpace(*p.Username))
		if *p.Username != "" && !profileUsername.MatchString(*p.Username) {
			return errors.New("Username must be 3-32 letters, numbers or underscores, starting with a letter or number.")
		}
		switch *p.Username {
		case "admin", "administrator", "canter", "support", "system", "moderator", "security":
			return errors.New("That username is reserved. Choose another.")
		}
	}
	if p.Presence != nil {
		switch *p.Presence {
		case "online", "away", "dnd", "invisible":
		default:
			return errors.New("Choose Online, Away, Do Not Disturb or Invisible.")
		}
	}
	return nil
}

const profileColumns = `nickname,COALESCE(username,''),bio,status,presence,avatar_version`

func scanAccountProfile(row pgx.Row) (AccountProfile, error) {
	var p AccountProfile
	err := row.Scan(&p.Nickname, &p.Username, &p.Bio, &p.Status, &p.Presence, &p.AvatarVersion)
	return p, err
}

func (s *Store) accountProfile(ctx context.Context, account string) (AccountProfile, error) {
	p, err := scanAccountProfile(s.pool.QueryRow(ctx, `SELECT `+profileColumns+` FROM account_profiles WHERE account_id=$1`, account))
	if errors.Is(err, pgx.ErrNoRows) {
		return AccountProfile{Presence: "online"}, nil
	}
	return p, err
}

// Re-encode a bounded raster image so uploaded metadata and active formats
// never become part of an avatar response.
func normalizeProfileAvatar(encoded string) ([]byte, string, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) > 512<<10 {
		return nil, "", errors.New("Choose a valid PNG or JPEG profile photo under 512 KB.")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "png" && format != "jpeg") || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || int64(cfg.Width)*int64(cfg.Height) > 1024*1024 {
		return nil, "", errors.New("Choose a PNG or JPEG profile photo of at most one megapixel.")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", errors.New("That profile photo could not be read.")
	}
	bounds := src.Bounds()
	side := min(bounds.Dx(), bounds.Dy())
	left, top := bounds.Min.X+(bounds.Dx()-side)/2, bounds.Min.Y+(bounds.Dy()-side)/2
	dst := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			dst.Set(x, y, src.At(left+x*side/256, top+y*side/256))
		}
	}
	var output bytes.Buffer
	if err := png.Encode(&output, dst); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(output.Bytes())
	return output.Bytes(), hex.EncodeToString(sum[:]), nil
}

func (s *Store) updateAccountProfile(ctx context.Context, account string, p accountProfilePatch) (AccountProfile, error) {
	if err := validateAccountProfile(&p); err != nil {
		return AccountProfile{}, err
	}
	var avatar []byte
	var version *string
	if p.AvatarData != nil {
		v := ""
		version = &v
		if *p.AvatarData != "" {
			var err error
			avatar, v, err = normalizeProfileAvatar(*p.AvatarData)
			if err != nil {
				return AccountProfile{}, err
			}
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AccountProfile{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO account_profiles(account_id) VALUES($1) ON CONFLICT DO NOTHING`, account); err != nil {
		return AccountProfile{}, err
	}
	profile, err := scanAccountProfile(tx.QueryRow(ctx, `UPDATE account_profiles SET
nickname=COALESCE($2,nickname),
username=CASE WHEN $3::text IS NULL THEN username ELSE NULLIF($3,'') END,
bio=COALESCE($4,bio),status=COALESCE($5,status),presence=COALESCE($6,presence),
avatar=CASE WHEN $7::text IS NULL THEN avatar ELSE $8 END,
avatar_version=COALESCE($7,avatar_version),updated_at=now()
WHERE account_id=$1 RETURNING `+profileColumns, account, p.Nickname, p.Username, p.Bio, p.Status, p.Presence, version, avatar))
	if err != nil {
		var conflict *pgconn.PgError
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			return AccountProfile{}, errUsernameTaken
		}
		return AccountProfile{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AccountProfile{}, err
	}
	return profile, nil
}

func (h *HTTPServer) meProfile(w http.ResponseWriter, r *http.Request, parts []string) {
	p, err := h.human(r)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if len(parts) == 1 && parts[0] == "avatar" {
		if r.Method != http.MethodGet {
			methodNotAllowed(w)
			return
		}
		var data []byte
		var version string
		if err := h.service.Store.pool.QueryRow(r.Context(), `SELECT avatar,avatar_version FROM account_profiles WHERE account_id=$1 AND avatar IS NOT NULL`, p.Account.ID).Scan(&data, &version); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				writeStoreError(w, ErrNotFound)
			} else {
				writeStoreError(w, err)
			}
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("ETag", `"`+version+`"`)
		if r.Header.Get("If-None-Match") == `"`+version+`"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(data)
		return
	}
	if len(parts) != 0 {
		writeStoreError(w, ErrNotFound)
		return
	}
	switch r.Method {
	case http.MethodGet:
		profile, err := h.service.Store.accountProfile(r.Context(), p.Account.ID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, profile)
	case http.MethodPatch:
		var patch accountProfilePatch
		if !decodeLimit(w, r, &patch, 768<<10) {
			return
		}
		profile, err := h.service.Store.updateAccountProfile(r.Context(), p.Account.ID, patch)
		if err != nil {
			if errors.Is(err, errUsernameTaken) {
				writeError(w, http.StatusConflict, err)
			} else {
				var database *pgconn.PgError
				if errors.As(err, &database) {
					writeError(w, http.StatusInternalServerError, errors.New("Your profile could not be saved. Try again."))
				} else {
					writeStoreError(w, err)
				}
			}
			return
		}
		writeJSON(w, http.StatusOK, profile)
	default:
		methodNotAllowed(w)
	}
}
