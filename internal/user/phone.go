package user

import "log/slog"

type Phone string

func (p Phone) LogValue() slog.Value {
	str := string(p)
	if len(str) < 4 {
		return slog.StringValue("******")
	}
	return slog.StringValue("******" + str[len(str)-2:])
}
