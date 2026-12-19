package numfmt

//go:generate go run ./gen cldr_data.go

type locale struct {
	id, digits, decimal, group, minus, plus, percent      string
	currencyDecimal, currencyGroup                        string
	decimalPat, percentPat, currencyPat, currencyAlphaPat string
	minGrouping                                           int
}

type symbol struct{ key, symbol string }

type currency struct {
	code   string
	digits int
}
