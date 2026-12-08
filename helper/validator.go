package helper

import (
	"net/mail"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

func Validate(s any) error {
	v := indirect(reflect.ValueOf(s))
	if !v.IsValid() || v.Kind() != reflect.Struct {
		return BadRequest("data tidak dapat divalidasi")
	}

	details := make(map[string]string)
	validateStruct(v, details)
	if len(details) > 0 {
		return Validation(details)
	}
	return nil
}

func validateStruct(v reflect.Value, details map[string]string) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.PkgPath != "" { 
			continue
		}
		fv := v.Field(i)

		inner := indirect(fv)
		if inner.IsValid() && inner.Kind() == reflect.Struct && inner.Type().PkgPath() != "time" {
			validateStruct(inner, details)
			continue
		}

		tag := sf.Tag.Get("validate")
		if tag == "" || tag == "-" {
			continue
		}
		if msg, failed := validateField(fv, tag); failed {
			details[jsonName(sf)] = msg
		}
	}
}

func validateField(fv reflect.Value, tag string) (string, bool) {
	val := indirect(fv) // tidak valid jika pointer nil
	empty := !val.IsValid() || val.IsZero()

	for _, part := range strings.Split(tag, ",") {
		rule, param, _ := strings.Cut(part, "=")
		rule = strings.TrimSpace(rule)
		param = strings.TrimSpace(param)

		switch rule {
		case "":
			continue
		case "omitempty":
			if empty {
				return "", false
			}
			continue
		case "required":
			if empty {
				return "wajib diisi", true
			}
			continue
		}

		if !val.IsValid() { 
			continue
		}
		if msg, failed := checkRule(val, rule, param); failed {
			return msg, true
		}
	}
	return "", false
}

func checkRule(val reflect.Value, rule, param string) (string, bool) {
	switch rule {
	case "email":
		if val.Kind() != reflect.String {
			return "format email tidak valid", true
		}
		s := val.String()
		addr, err := mail.ParseAddress(s)
		if err != nil || addr.Address != s {
			return "format email tidak valid", true
		}
		return "", false

	case "numeric":
		switch val.Kind() {
		case reflect.String:
			if _, err := strconv.ParseFloat(val.String(), 64); err != nil {
				return "harus berupa angka", true
			}
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
			reflect.Float32, reflect.Float64:
			// sudah angka
		default:
			return "harus berupa angka", true
		}
		return "", false

	case "oneof":
		s, ok := stringify(val)
		options := strings.Fields(param)
		if ok {
			for _, opt := range options {
				if opt == s {
					return "", false
				}
			}
		}
		return "harus salah satu dari: " + strings.Join(options, ", "), true

	case "min", "gte", "max", "lte", "gt", "lt", "len":
		n, ok := measure(val)
		limit, err := strconv.ParseFloat(param, 64)
		if !ok || err != nil {
			return "tidak valid (" + rule + ")", true
		}
		unit := unitFor(val)
		switch rule {
		case "min", "gte":
			if n < limit {
				return "minimal " + param + unit, true
			}
		case "max", "lte":
			if n > limit {
				return "maksimal " + param + unit, true
			}
		case "gt":
			if n <= limit {
				return "harus lebih besar dari " + param, true
			}
		case "lt":
			if n >= limit {
				return "harus lebih kecil dari " + param, true
			}
		case "len":
			if n != limit {
				return "panjang harus tepat " + param + unit, true
			}
		}
		return "", false

	default:
		return "tidak valid (" + rule + ")", true
	}
}

func measure(v reflect.Value) (float64, bool) {
	switch v.Kind() {
	case reflect.String:
		return float64(utf8.RuneCountInString(v.String())), true
	case reflect.Slice, reflect.Array, reflect.Map:
		return float64(v.Len()), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(v.Uint()), true
	case reflect.Float32, reflect.Float64:
		return v.Float(), true
	default:
		return 0, false
	}
}

func stringify(v reflect.Value) (string, bool) {
	switch v.Kind() {
	case reflect.String:
		return v.String(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10), true
	default:
		return "", false
	}
}

func unitFor(v reflect.Value) string {
	switch v.Kind() {
	case reflect.String:
		return " karakter"
	case reflect.Slice, reflect.Array, reflect.Map:
		return " item"
	default:
		return ""
	}
}

func jsonName(sf reflect.StructField) string {
	name := strings.SplitN(sf.Tag.Get("json"), ",", 2)[0]
	if name == "" || name == "-" {
		return sf.Name
	}
	return name
}

func indirect(v reflect.Value) reflect.Value {
	for v.IsValid() && (v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface) {
		if v.IsNil() {
			return reflect.Value{}
		}
		v = v.Elem()
	}
	return v
}