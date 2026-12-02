package model

import (
	"math"
	"testing"
	"time"
)

func TestDetectCurrency(t *testing.T) {
	tests := map[string]string{
		"USD 12.50": "USD", "$3.99": "USD", "HK$ 20": "HKD",
		"NT$800": "TWD", "¥30": "CNY", "2000円": "JPY",
	}
	for input, want := range tests {
		if got := DetectCurrency(input); got != want {
			t.Errorf("DetectCurrency(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestParseAndConvertCurrency(t *testing.T) {
	for input, want := range map[string]float64{"$1,234.56": 1234.56, "€1.234,56": 1234.56, "CNY 20": 20} {
		got, ok := ParsePriceAmount(input)
		if !ok || math.Abs(got-want) > 0.0001 {
			t.Errorf("ParsePriceAmount(%q) = %v, %v; want %v, true", input, got, ok, want)
		}
	}
	got, err := ConvertCurrency(12, "USD", "CNY", map[string]float64{"EUR": 1, "USD": 1.2, "CNY": 8})
	if err != nil || math.Abs(got-80) > 0.0001 {
		t.Fatalf("ConvertCurrency() = %v, %v; want 80, nil", got, err)
	}
}

func TestParseServerSubscription(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*60*60)
	now := time.Date(2026, 9, 19, 12, 0, 0, 0, loc)
	server := &Server{
		Common:      Common{ID: 42},
		Name:        "node-a",
		StartDate:   time.Date(2026, 1, 1, 0, 0, 0, 0, loc),
		EndDate:     time.Date(2026, 9, 1, 0, 0, 0, 0, loc),
		Price:       "3.99",
		PriceUnit:   "月",
		Currency:    "USD",
		AutoRenewal: true,
	}
	got := ParseServerSubscription(server, now)
	if got.ServerID != 42 || got.Name != "node-a" || got.Group != ServerSubscriptionGroup {
		t.Fatalf("unexpected identity fields: %+v", got)
	}
	if got.StartDate.Format("2006-01-02") != "2026-01-01" {
		t.Fatalf("unexpected start date: %v", got.StartDate)
	}
	if got.EndDate.Format("2006-01-02") != "2026-10-01" {
		t.Fatalf("unexpected renewed end date: %v", got.EndDate)
	}
	if got.Price != "3.99" {
		t.Fatalf("unexpected price: %q", got.Price)
	}
	if got.PriceUnit != "月" {
		t.Fatalf("unexpected price unit: %q", got.PriceUnit)
	}
	if got.Currency != "USD" || !got.AutoRenewal {
		t.Fatalf("unexpected currency: %q", got.Currency)
	}

	server.EndDate = time.Time{}
	server.PriceUnit = "永续"
	server.Price = "100"
	got = ParseServerSubscription(server, now)
	if !got.Lifetime || !got.EndDate.IsZero() {
		t.Fatalf("lifetime server subscription was not recognized: %+v", got)
	}
}

func TestMigrateServerBillingFromPublicNote(t *testing.T) {
	server := &Server{
		Common: Common{ID: 7},
		Name:   "legacy-node",
		PublicNote: `{"billingDataMod":{"startDate":"2026-01-01","endDate":"2026-12-01","cycle":"季","amount":"$12.50","autoRenewal":"1"},` +
			`"planDataMod":{"bandwidth":"1Gbps"},"countryCode":"US"}`,
	}
	if !MigrateServerBillingFromPublicNote(server) {
		t.Fatalf("expected migration to return true")
	}
	if server.StartDate.Format("2006-01-02") != "2026-01-01" {
		t.Fatalf("migrated StartDate = %v", server.StartDate)
	}
	if server.EndDate.Format("2006-01-02") != "2026-12-01" {
		t.Fatalf("migrated EndDate = %v", server.EndDate)
	}
	if server.Price != "12.50" || server.Currency != "USD" || server.PriceUnit != "季度" || !server.AutoRenewal {
		t.Fatalf("migrated billing = %+v", server)
	}
	if server.PublicNote == "" || server.PublicNote == "{}" {
		t.Fatalf("expected planDataMod and countryCode to be preserved, got %q", server.PublicNote)
	}
	if MigrateServerBillingFromPublicNote(server) {
		t.Fatalf("expected second migration call to be a no-op")
	}
}

func TestSubscriptionRemainingDays(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*60*60)
	now := time.Date(2026, 9, 19, 23, 59, 0, 0, location)
	end := time.Date(2026, 9, 20, 0, 0, 0, 0, location)
	if got := SubscriptionRemainingDays(now, end); got != 1 {
		t.Fatalf("remaining days = %d, want 1", got)
	}
}

func TestRenewSubscriptionEndDate(t *testing.T) {
	location := time.FixedZone("UTC+8", 8*60*60)
	now := time.Date(2026, 9, 20, 9, 0, 0, 0, location)

	tests := []struct {
		name    string
		end     time.Time
		cycle   string
		want    time.Time
		renewed bool
	}{
		{
			name:    "renews expired monthly subscription through today",
			end:     time.Date(2026, 7, 20, 0, 0, 0, 0, location),
			cycle:   "月",
			want:    time.Date(2026, 9, 20, 0, 0, 0, 0, location),
			renewed: true,
		},
		{
			name:    "keeps future expiration",
			end:     time.Date(2027, 9, 20, 0, 0, 0, 0, location),
			cycle:   "年",
			want:    time.Date(2027, 9, 20, 0, 0, 0, 0, location),
			renewed: false,
		},
		{
			name:    "does not renew lifetime subscription",
			end:     time.Date(2025, 9, 20, 0, 0, 0, 0, location),
			cycle:   "永续",
			want:    time.Date(2025, 9, 20, 0, 0, 0, 0, location),
			renewed: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, renewed := RenewSubscriptionEndDate(test.end, test.cycle, now)
			if renewed != test.renewed || !got.Equal(test.want) {
				t.Fatalf("RenewSubscriptionEndDate() = (%s, %t), want (%s, %t)", got, renewed, test.want, test.renewed)
			}
		})
	}
}

func TestIsLifetimeSubscriptionCycle(t *testing.T) {
	lifetime := []string{"永续", "永久", "lifetime", " Lifetime ", "LIFETIME"}
	for _, value := range lifetime {
		if !IsLifetimeSubscriptionCycle(value) {
			t.Errorf("IsLifetimeSubscriptionCycle(%q) = false, want true", value)
		}
	}
	recurring := []string{"月", "年", "month", "", "季"}
	for _, value := range recurring {
		if IsLifetimeSubscriptionCycle(value) {
			t.Errorf("IsLifetimeSubscriptionCycle(%q) = true, want false", value)
		}
	}
}
