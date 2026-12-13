package compute

import (
	"context"
	"errors"
	"net/url"
	"regexp"
)

const sandboxBootGroupName = "canter-sandbox-boot"
const sandboxBootDescription = "Canter prebuilt sandbox startup; outbound only"

var sandboxGroupUUID = regexp.MustCompile(`^[a-f0-9]{8}-([a-f0-9]{4}-){3}[a-f0-9]{12}$`)

// The operator may provide an outbound-only group for prebuilt sandbox boots.
// It is shared, never owned by a VM. SSH is still attached after readiness.
func (c *Client) sandboxBootGroup(ctx context.Context, s session) (string, error) {
	invalid := errors.New("sandbox boot policy could not be verified")
	if !ValidAllocationID(s.ProjectID) {
		return "", invalid
	}
	var out struct {
		Groups []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			ProjectID   string `json:"project_id"`
			Shared      bool   `json:"shared"`
			Rules       []struct {
				GroupID            string  `json:"security_group_id"`
				Direction          string  `json:"direction"`
				Family             string  `json:"ethertype"`
				Protocol           *string `json:"protocol"`
				Min                *int    `json:"port_range_min"`
				Max                *int    `json:"port_range_max"`
				RemoteGroup        *string `json:"remote_group_id"`
				RemoteAddressGroup *string `json:"remote_address_group_id"`
				Prefix             *string `json:"remote_ip_prefix"`
			} `json:"security_group_rules"`
		} `json:"security_groups"`
		Links []struct {
			Rel string `json:"rel"`
		} `json:"security_groups_links"`
	}
	q := url.Values{"name": {sandboxBootGroupName}, "project_id": {s.ProjectID}}
	if err := c.get(ctx, s.NetworkURL+"/v2.0/security-groups?"+q.Encode(), &out); err != nil {
		return "", invalid
	}
	if out.Groups == nil || len(out.Links) != 0 || len(out.Groups) > 1 {
		return "", invalid
	}
	if len(out.Groups) == 0 {
		return "", nil
	}
	g := out.Groups[0]
	if !sandboxGroupUUID.MatchString(g.ID) || g.Name != sandboxBootGroupName || g.Description != sandboxBootDescription || g.ProjectID != s.ProjectID || g.Shared || len(g.Rules) != 2 {
		return "", invalid
	}
	seen := map[string]bool{}
	for _, r := range g.Rules {
		if r.GroupID != g.ID || r.Direction != "egress" || (r.Family != "IPv4" && r.Family != "IPv6") || seen[r.Family] || r.Protocol != nil || r.Min != nil || r.Max != nil || r.RemoteGroup != nil || r.RemoteAddressGroup != nil || r.Prefix != nil {
			return "", invalid
		}
		seen[r.Family] = true
	}
	return g.ID, nil
}
