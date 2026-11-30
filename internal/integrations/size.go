package integrations

import (
	"math"
	"strconv"
)

// SizeValue turns a byte count into a value with a readable unit (GB, TB),
// keeping two decimals at most.
func SizeValue(key, label string, b float64) Value {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	i := 0
	n := b
	for n >= 1000 && i < len(units)-1 {
		n /= 1000
		i++
	}
	n = math.Round(n*100) / 100
	return Value{Key: key, Label: label, Value: strconv.FormatFloat(n, 'f', -1, 64), Number: &n, Unit: units[i]}
}

// CountValue is a whole number.
func CountValue(key, label string, n int) Value {
	f := float64(n)
	return Value{Key: key, Label: label, Value: strconv.Itoa(n), Number: &f}
}
