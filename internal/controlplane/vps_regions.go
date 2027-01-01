package controlplane

import (
	"fmt"
	"regexp"
	"strings"
)

// VPSRegion separates the Studio label from the private compute endpoint.
// Listings are an operator allowlist. Capacity and pricing are checked at pairing.
type VPSRegion struct {
	Code   string
	target string
}

var regionCode = regexp.MustCompile(`^[a-z]{2}-(east|west|north|south|central|northeast|northwest|southeast|southwest)-[1-9][0-9]?$`)
var regionTarget = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

func ParseVPSRegions(setting, defaultRegion string) ([]VPSRegion, error) {
	if strings.TrimSpace(setting) == "" {
		// Only advertise the configured location. Unknown installations retain
		// their normal automatic placement without exposing internal names.
		code := map[string]string{
			"us-east": "us-south-1", "us-east2": "us-central-1", "us-west": "us-west-1",
			"eu-west1": "nl-west-1", "eu-west3": "nl-west-2", "eu-west2": "fr-north-1",
			"eu-north1": "lv-central-2", "eu-north2": "lv-central-1", "eu-north1b": "lv-central-3",
			"eu-north3": "fi-south-1", "asia-east1": "hk-east-1",
		}[defaultRegion]
		if code == "" {
			return nil, nil
		}
		return []VPSRegion{{code, defaultRegion}}, nil
	}
	var regions []VPSRegion
	codes, targets := map[string]bool{}, map[string]bool{}
	for _, entry := range strings.Split(setting, ",") {
		code, target, _ := strings.Cut(strings.TrimSpace(entry), "=")
		if !regionCode.MatchString(code) || !regionTarget.MatchString(target) || codes[code] || targets[target] {
			return nil, fmt.Errorf("CANTER_VPS_REGIONS requires unique country-direction-number=region entries")
		}
		regions = append(regions, VPSRegion{code, target})
		codes[code], targets[target] = true, true
	}
	return regions, nil
}

func (s *Service) vpsLocation(code string) (VPSRegion, error) {
	if code == "" && len(s.VPSRegions) == 0 {
		return VPSRegion{}, nil
	}
	for _, region := range s.VPSRegions {
		if code == "" || region.Code == code {
			return region, nil
		}
	}
	return VPSRegion{}, fmt.Errorf("%w: choose a listed VPS region", ErrConflict)
}

func (s *Service) vpsRegionCodes() []string {
	codes := make([]string, 0, len(s.VPSRegions))
	for _, region := range s.VPSRegions {
		codes = append(codes, region.Code)
	}
	return codes
}
