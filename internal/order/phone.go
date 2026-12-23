package order

import "log/slog"

// Phone represents a customer phone number.
type Phone string

// LogValue implements slog.LogValuer.
// When an Order struct or Phone value is logged, slog automatically calls this method,
// masking the number so full phone numbers never reach stdout or log aggregators
func (p Phone) LogValue() slog.Value {
	str := string(p)
	if len(str) < 4 {
		return slog.StringValue("******")
	}
	// Redact all digits except the final 2 digits (e.g. "0911223344" -> "******44")
	return slog.StringValue("******" + str[len(str)-2:])
}
