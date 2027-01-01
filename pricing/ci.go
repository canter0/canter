package pricing

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"time"
)

const (
	CIRateVersionV1            = "ci-free-hour-2026-11-v1"
	CIRateVersionV2            = "ci-free-hour-2026-11-v2"
	CIRateVersion              = "ci-free-hour-2026-12-v3"
	CIFreeSeconds        int64 = 3600
	CIMaxRuntimeSeconds  int64 = 6 * 3600
	CIChargeUnitsPerCent       = 600_000
)

// New runner contracts and the public calculators read the same rate sheet.
// Never edit an admitted version in place. Preserve it in CICatalogForVersion
// when publishing the next one, together with its database constraint.
//
//go:embed ci-rates.json
var ciRateJSON []byte

var currentCIRates = func() map[string]int64 {
	var sheet CICatalog
	if err := json.Unmarshal(ciRateJSON, &sheet); err != nil {
		panic(err)
	}
	rates := make(map[string]int64, len(sheet.Sizes))
	for _, size := range sheet.Sizes {
		rates[size.ID] = size.MicrosPerMinute
	}
	if sheet.Version != CIRateVersion || rates["linux-x64-2"] <= 0 || rates["linux-x64-4"] <= 0 {
		panic("invalid CI rate sheet")
	}
	return rates
}()

type CISize struct {
	ID                        string `json:"id"`
	Label                     string `json:"label"`
	VCPUs                     int    `json:"vcpus"`
	MemoryMiB                 int    `json:"memoryMiB"`
	MicrosPerMinute           int64  `json:"microsPerMinute"`
	BlacksmithMicrosPerMinute int64  `json:"blacksmithMicrosPerMinute"`
}

type CICatalog struct {
	Version             string   `json:"version"`
	Currency            string   `json:"currency"`
	FreeSecondsPerRun   int64    `json:"freeSecondsPerRun"`
	MaxExecutionSeconds int64    `json:"maxExecutionSeconds"`
	MonthlyMinuteLimit  *int64   `json:"monthlyMinuteLimit"`
	MaxVCPUs            int      `json:"maxVcpus"`
	ReferenceURL        string   `json:"referenceUrl"`
	Sizes               []CISize `json:"sizes"`
}

type CIUsage struct {
	ElapsedSeconds  int64 `json:"elapsedSeconds"`
	FreeSeconds     int64 `json:"freeSeconds"`
	BillableSeconds int64 `json:"billableSeconds"`
	ChargeUnits     int64 `json:"chargeUnits"`
	CostMicros      int64 `json:"costMicros"`
	Remainder       int64 `json:"remainder"`
}

type CIChargeSegment struct {
	PeriodStart            time.Time `json:"periodStart"`
	FromBillableSeconds    int64     `json:"fromBillableSeconds"`
	ThroughBillableSeconds int64     `json:"throughBillableSeconds"`
	ChargeUnits            int64     `json:"chargeUnits"`
}

func CurrentCI() CICatalog {
	catalog, _ := CICatalogForVersion(CIRateVersion)
	return catalog
}

func CICatalogForVersion(version string) (CICatalog, bool) {
	var small, large int64
	switch version {
	case CIRateVersionV1:
		small, large = 2000, 4000
	case CIRateVersionV2:
		small, large = 1000, 2000
	case CIRateVersion:
		small, large = currentCIRates["linux-x64-2"], currentCIRates["linux-x64-4"]
	default:
		return CICatalog{}, false
	}
	return CICatalog{
		Version: version, Currency: "USD", FreeSecondsPerRun: CIFreeSeconds, MaxExecutionSeconds: CIMaxRuntimeSeconds,
		MaxVCPUs: 4, ReferenceURL: "https://www.blacksmith.sh/pricing",
		Sizes: []CISize{
			{ID: "linux-x64-2", Label: "canter-2vcpu-ubuntu-2404", VCPUs: 2, MemoryMiB: 8192, MicrosPerMinute: small, BlacksmithMicrosPerMinute: 4000},
			{ID: "linux-x64-4", Label: "canter-4vcpu-ubuntu-2404", VCPUs: 4, MemoryMiB: 16384, MicrosPerMinute: large, BlacksmithMicrosPerMinute: 8000},
		},
	}, true
}

func FindCI(id string) (CISize, bool) {
	return FindCIContract(CIRateVersion, id)
}

func FindCIContract(version, id string) (CISize, bool) {
	catalog, ok := CICatalogForVersion(version)
	if !ok {
		return CISize{}, false
	}
	for _, size := range catalog.Sizes {
		if size.ID == id || size.Label == id {
			return size, true
		}
	}
	return CISize{}, false
}

func CalculateCI(sizeID string, elapsedSeconds int64) (CIUsage, error) {
	return CalculateCIForVersion(CIRateVersion, sizeID, elapsedSeconds)
}

func CalculateCIForVersion(version, sizeID string, elapsedSeconds int64) (CIUsage, error) {
	size, ok := FindCIContract(version, sizeID)
	if !ok || elapsedSeconds < 0 || elapsedSeconds > 366*86400 {
		return CIUsage{}, fmt.Errorf("invalid CI size or elapsed runtime")
	}
	free := min(elapsedSeconds, CIFreeSeconds)
	billable := elapsedSeconds - free
	units := billable * size.MicrosPerMinute
	return CIUsage{
		ElapsedSeconds: elapsedSeconds, FreeSeconds: free, BillableSeconds: billable,
		ChargeUnits: units, CostMicros: units / 60, Remainder: units % 60,
	}, nil
}

func CIChargeCents(chargeUnits int64) (cents, remainder int64, err error) {
	if chargeUnits < 0 {
		return 0, 0, fmt.Errorf("invalid CI charge units")
	}
	return chargeUnits / CIChargeUnitsPerCent, chargeUnits % CIChargeUnitsPerCent, nil
}

func CIChargeSegments(sizeID string, executionStartedAt time.Time, fromElapsedSeconds, toElapsedSeconds int64) ([]CIChargeSegment, error) {
	return CIChargeSegmentsForVersion(CIRateVersion, sizeID, executionStartedAt, fromElapsedSeconds, toElapsedSeconds)
}

func CIChargeSegmentsForVersion(version, sizeID string, executionStartedAt time.Time, fromElapsedSeconds, toElapsedSeconds int64) ([]CIChargeSegment, error) {
	size, ok := FindCIContract(version, sizeID)
	if !ok || executionStartedAt.IsZero() || executionStartedAt.Year() < 1970 || executionStartedAt.Year() > 9998 || fromElapsedSeconds < 0 || fromElapsedSeconds > toElapsedSeconds || toElapsedSeconds > 366*86400 {
		return nil, fmt.Errorf("invalid CI metering interval")
	}
	out := []CIChargeSegment{}
	from := max(int64(0), fromElapsedSeconds-CIFreeSeconds)
	through := max(int64(0), toElapsedSeconds-CIFreeSeconds)
	base := executionStartedAt.UTC().Add(time.Duration(CIFreeSeconds) * time.Second)
	for from < through {
		first := base.Add(time.Duration(from+1) * time.Second)
		period := time.Date(first.Year(), first.Month(), 1, 0, 0, 0, 0, time.UTC)
		boundary := period.AddDate(0, 1, 0)
		last := min(through, int64((boundary.Sub(base)-time.Nanosecond)/time.Second))
		if last <= from {
			return nil, fmt.Errorf("invalid CI metering boundary")
		}
		out = append(out, CIChargeSegment{PeriodStart: period, FromBillableSeconds: from, ThroughBillableSeconds: last, ChargeUnits: (last - from) * size.MicrosPerMinute})
		from = last
	}
	return out, nil
}
