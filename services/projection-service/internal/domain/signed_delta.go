package domain

import "github.com/shopspring/decimal"

func SignedDelta(entryType string, amount decimal.Decimal) decimal.Decimal {
	if entryType == "DEBIT" {
		return amount.Neg()
	}
	return amount
}
