package pricing

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
)

func TestCIFreeHourAndOverage(t *testing.T) {
	tests := []struct {
		size     string
		seconds  int64
		billable int64
		units    int64
		micros   int64
	}{
		{"linux-x64-2", 0, 0, 0, 0},
		{"linux-x64-2", 3599, 0, 0, 0},
		{"linux-x64-2", 3600, 0, 0, 0},
		{"linux-x64-2", 3601, 1, 2000, 33},
		{"linux-x64-2", 3660, 60, 120000, 2000},
		{"linux-x64-2", 7200, 3600, 7200000, 120000},
		{"linux-x64-4", 3600, 0, 0, 0},
		{"linux-x64-4", 3601, 1, 4000, 66},
		{"linux-x64-4", 3660, 60, 240000, 4000},
		{"linux-x64-4", 4200, 600, 2400000, 40000},
		{"linux-x64-4", 7200, 3600, 14400000, 240000},
	}
	for _, test := range tests {
		t.Run(test.size+"/"+strconv.FormatInt(test.seconds, 10), func(t *testing.T) {
			got, err := CalculateCIForVersion(CIRateVersionV1, test.size, test.seconds)
			if err != nil {
				t.Fatal(err)
			}
			if got.ElapsedSeconds != test.seconds || got.FreeSeconds != min(test.seconds, CIFreeSeconds) || got.BillableSeconds != test.billable || got.ChargeUnits != test.units || got.CostMicros != test.micros || got.CostMicros*60+got.Remainder != got.ChargeUnits {
				t.Fatalf("unexpected usage: %+v", got)
			}
		})
	}
}

func TestCIEveryRunnerGetsFreeHourWithoutMonthlyQuota(t *testing.T) {
	for run := 0; run < 1000; run++ {
		usage, err := CalculateCI("linux-x64-4", 3600)
		if err != nil || usage.ChargeUnits != 0 {
			t.Fatalf("run %d: usage=%+v error=%v", run, usage, err)
		}
	}
	catalog := CurrentCI()
	if catalog.MonthlyMinuteLimit != nil || catalog.FreeSecondsPerRun != 3600 || catalog.MaxVCPUs != 4 {
		t.Fatalf("unexpected free policy: %+v", catalog)
	}
}

func TestCICurrentRatesAndLabels(t *testing.T) {
	catalog := CurrentCI()
	if catalog.Version != CIRateVersion || catalog.Currency != "USD" {
		t.Fatalf("invalid catalog: %+v", catalog)
	}
	for _, size := range catalog.Sizes {
		if size.MicrosPerMinute != map[string]int64{"linux-x64-2": 900, "linux-x64-4": 1800}[size.ID] || size.VCPUs > catalog.MaxVCPUs {
			t.Fatalf("invalid rate: %+v", size)
		}
		byLabel, ok := FindCI(size.Label)
		if !ok || byLabel != size {
			t.Fatalf("label did not resolve: %s", size.Label)
		}
	}
	catalog.Sizes[0].MicrosPerMinute = 1
	if CurrentCI().Sizes[0].MicrosPerMinute != 900 {
		t.Fatal("catalog mutation escaped the caller")
	}
}

// Mirror the examples in the public runner guide through the billing path.
func TestCIRunnerGuideExamples(t *testing.T) {
	for _, test := range []struct {
		size         string
		singleMicros int64
		monthlyCents int64
	}{
		{"linux-x64-2", 13500, 1800},
		{"linux-x64-4", 27000, 3600},
	} {
		t.Run(test.size, func(t *testing.T) {
			job, err := CalculateCI(test.size, 75*60)
			if err != nil || job.BillableSeconds != 15*60 || job.CostMicros != test.singleMicros {
				t.Fatalf("75-minute job: usage=%+v error=%v", job, err)
			}

			// 200 jobs with 100 paid minutes each, after each job's own free hour.
			longJob, err := CalculateCI(test.size, 160*60)
			if err != nil {
				t.Fatal(err)
			}
			cents, remainder, err := CIChargeCents(200 * longJob.ChargeUnits)
			if err != nil || cents != test.monthlyCents || remainder != 0 {
				t.Fatalf("20,000 paid minutes: cents=%d remainder=%d error=%v", cents, remainder, err)
			}
		})
	}
}

func TestCIFractionalChargesSurviveAggregation(t *testing.T) {
	var total int64
	for run := 0; run < 2000; run++ {
		usage, err := CalculateCI("linux-x64-2", 3601)
		if err != nil {
			t.Fatal(err)
		}
		total += usage.ChargeUnits
	}
	cents, remainder, err := CIChargeCents(total)
	if err != nil || cents != 3 || remainder != 0 {
		t.Fatalf("lost fractional charges: cents=%d remainder=%d error=%v", cents, remainder, err)
	}
	cents, remainder, err = CIChargeCents(599999)
	if err != nil || cents != 0 || remainder != 599999 {
		t.Fatalf("rounded a partial cent: %d %d %v", cents, remainder, err)
	}
}

func TestCIRejectsInvalidMetering(t *testing.T) {
	for _, test := range []struct {
		size    string
		seconds int64
	}{
		{"", 3600}, {"linux-x64-8", 3600}, {"linux-arm-2", 3600},
		{"linux-x64-2", -1}, {"linux-x64-2", 366*86400 + 1},
	} {
		if _, err := CalculateCI(test.size, test.seconds); err == nil {
			t.Fatalf("accepted invalid input: %+v", test)
		}
	}
	if _, _, err := CIChargeCents(-1); err == nil {
		t.Fatal("accepted negative charge")
	}
}

func TestCICatalogIncludesExplicitUnlimitedMonthlyMinutes(t *testing.T) {
	data, err := json.Marshal(CurrentCI())
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err = json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	limit, present := out["monthlyMinuteLimit"]
	if !present || limit != nil {
		t.Fatalf("monthly policy is missing or limited: %s", data)
	}
}

func TestCIVersionsCoexist(t *testing.T) {
	for version, cost := range map[string]int64{CIRateVersionV1: 120000, CIRateVersionV2: 60000, CIRateVersion: 54000} {
		free, err := CalculateCIForVersion(version, "linux-x64-2", 3600)
		if err != nil || free.CostMicros != 0 {
			t.Fatalf("%s free hour: %+v %v", version, free, err)
		}
		paid, err := CalculateCIForVersion(version, "linux-x64-2", 7200)
		if err != nil || paid.CostMicros != cost {
			t.Fatalf("%s paid hour: %+v %v", version, paid, err)
		}
	}
}

func TestWebCIRatesMatchCatalog(t *testing.T) {
	raw, err := os.ReadFile("ci-rates.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture CICatalog
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(CurrentCI())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("web CI rates differ from Go catalog:\nfixture: %s\ncatalog: %s", got, want)
	}
}
