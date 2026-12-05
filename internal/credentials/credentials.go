package credentials

import (
	"net/url"
	"strings"
)

func Values(cred string) (url.Values, bool) {
	params, err := url.ParseQuery(cred)
	return params, err == nil
}

func Email(cred string) string {
	params, ok := Values(cred)
	if !ok {
		return ""
	}
	return params.Get("Email")
}

func Matches(a, b string) bool {
	da, erra := url.QueryUnescape(a)
	db, errb := url.QueryUnescape(b)
	if erra != nil {
		da = a
	}
	if errb != nil {
		db = b
	}
	return strings.EqualFold(da, db)
}

func Select(list []string, email string) string {
	for _, c := range list {
		if Matches(Email(c), email) {
			return c
		}
	}
	return ""
}
