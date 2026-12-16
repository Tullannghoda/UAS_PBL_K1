package service

import (
	"testing"
	"time"
)

func TestCalculateCategoryLeadHours(t *testing.T) {
	tests := []struct {
		name  string
		input LeadTimeInput
		want  int
	}{
		{
			name: "normal orders",
			input: LeadTimeInput{
				BaseLeadTimeHours: 4,
				BusyThreshold:     5,
				ExtraHoursPerStep: 1,
				MaxExtraHours:     3,
				ActiveOrderCount:  4,
			},
			want: 4,
		},
		{
			name: "first busy step",
			input: LeadTimeInput{
				BaseLeadTimeHours: 4,
				BusyThreshold:     5,
				ExtraHoursPerStep: 1,
				MaxExtraHours:     3,
				ActiveOrderCount:  5,
			},
			want: 5,
		},
		{
			name: "second busy step",
			input: LeadTimeInput{
				BaseLeadTimeHours: 4,
				BusyThreshold:     5,
				ExtraHoursPerStep: 1,
				MaxExtraHours:     3,
				ActiveOrderCount:  10,
			},
			want: 6,
		},
		{
			name: "maximum extra hours",
			input: LeadTimeInput{
				BaseLeadTimeHours: 4,
				BusyThreshold:     5,
				ExtraHoursPerStep: 1,
				MaxExtraHours:     2,
				ActiveOrderCount:  20,
			},
			want: 6,
		},
		{
			name: "invalid threshold",
			input: LeadTimeInput{
				BaseLeadTimeHours: 24,
				BusyThreshold:     0,
				ExtraHoursPerStep: 12,
				MaxExtraHours:     24,
				ActiveOrderCount:  10,
			},
			want: 24,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateCategoryLeadHours(tt.input)
			if got != tt.want {
				t.Errorf("got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestCalculateEarliestPickup(t *testing.T) {
	orderTime := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	want := orderTime.Add(24 * time.Hour)

	got := CalculateEarliestPickup(orderTime, 24)

	if !got.Equal(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCalculateLatestPickup(t *testing.T) {
	base := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)

	tests := []struct {
		name  string
		input []time.Time
		want  time.Time
	}{
		{
			name:  "multiple categories",
			input: []time.Time{base.Add(24 * time.Hour), base.Add(336 * time.Hour), base.Add(48 * time.Hour)},
			want:  base.Add(336 * time.Hour),
		},
		{
			name:  "empty categories",
			input: []time.Time{},
			want:  time.Time{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CalculateLatestPickup(tt.input)
			if !got.Equal(tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestValidateMinimumOrderQuantity(t *testing.T) {
	tests := []struct {
		name     string
		quantity int
		minimum  int
		want     bool
	}{
		{"below minimum", 5, 10, false},
		{"exact minimum", 10, 10, true},
		{"above minimum", 15, 10, true},
		{"zero quantity", 0, 10, false},
		{"negative quantity", -1, 10, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ValidateMinimumOrderQuantity(tt.quantity, tt.minimum)
			if got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCalculateItemSubtotal(t *testing.T) {
	input := OrderPriceInput{
		Quantity:          2,
		BasePrice:         100000,
		VariantAdjustment: 20000,
		ToppingPrices:     []int64{5000, 10000},
	}

	const want int64 = 270000

	got := CalculateItemSubtotal(input)

	if got != want {
		t.Errorf("got %d, want %d", got, want)
	}
}
