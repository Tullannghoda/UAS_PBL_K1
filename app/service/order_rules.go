package service

import "time"

// LeadTimeInput contains the parameters used to calculate category lead time.
type LeadTimeInput struct {
	BaseLeadTimeHours int
	BusyThreshold     int
	ExtraHoursPerStep int
	MaxExtraHours     int
	ActiveOrderCount  int
}

// CalculateCategoryLeadHours calculates additional lead time based on active orders.
func CalculateCategoryLeadHours(in LeadTimeInput) int {
	leadHours := in.BaseLeadTimeHours

	// No additional lead time if the threshold is invalid.
	if in.BusyThreshold <= 0 {
		return leadHours
	}

	// Active orders determine how many additional lead-time steps are needed.
	steps := in.ActiveOrderCount / in.BusyThreshold
	extraHours := steps * in.ExtraHoursPerStep

	// Limit the additional lead time.
	if in.MaxExtraHours >= 0 && extraHours > in.MaxExtraHours {
		extraHours = in.MaxExtraHours
	}

	if extraHours < 0 {
		extraHours = 0
	}

	return leadHours + extraHours
}

// CalculateEarliestPickup calculates the earliest pickup time
// based on the order time and required lead time.
func CalculateEarliestPickup(orderTime time.Time, leadTimeHours int) time.Time {
	return orderTime.Add(time.Duration(leadTimeHours) * time.Hour)
}

// CalculateLatestPickup returns the latest pickup time among multiple categories.
func CalculateLatestPickup(pickupTimes []time.Time) time.Time {
	if len(pickupTimes) == 0 {
		return time.Time{}
	}

	latest := pickupTimes[0]

	for _, pickupTime := range pickupTimes[1:] {
		if pickupTime.After(latest) {
			latest = pickupTime
		}
	}

	return latest
}

// ValidateMinimumOrderQuantity checks whether the requested quantity
// meets the product's minimum order quantity.
func ValidateMinimumOrderQuantity(quantity, minOrderQty int) bool {
	return quantity >= minOrderQty && quantity > 0
}

type OrderPriceInput struct {
	Quantity          int
	BasePrice         int64
	VariantAdjustment int64
	ToppingPrices     []int64
}

// CalculateItemSubtotal calculates the subtotal of one order item.
func CalculateItemSubtotal(in OrderPriceInput) int64 {
	unitPrice := in.BasePrice + in.VariantAdjustment

	for _, toppingPrice := range in.ToppingPrices {
		unitPrice += toppingPrice
	}

	return unitPrice * int64(in.Quantity)
}
