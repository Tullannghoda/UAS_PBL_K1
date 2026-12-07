package helper

import (
	"errors"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

var validate = newValidator()

func newValidator() *validator.Validate {
	v := validator.New()
	v.RegisterTagNameFunc(func(f reflect.StructField) string {
		name := strings.SplitN(f.Tag.Get("json"), ",", 2)[0]
		if name == "-" {
			return ""
		}
		if name == "" {
			return f.Name
		}
		return name
	})
	return v
}

func Validate(s any) error {
	err := validate.Struct(s)
	if err == nil {
		return nil
	}

	var verrs validator.ValidationErrors
	if errors.As(err, &verrs) {
		details := make(map[string]string, len(verrs))
		for _, fe := range verrs {
			details[fe.Field()] = validationMessage(fe)
		}
		return Validation(details)
	}

	return BadRequest("data tidak dapat divalidasi")
}

func validationMessage(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "wajib diisi"
	case "email":
		return "format email tidak valid"
	case "min", "gte":
		return "minimal " + fe.Param() + unitFor(fe)
	case "max", "lte":
		return "maksimal " + fe.Param() + unitFor(fe)
	case "gt":
		return "harus lebih besar dari " + fe.Param()
	case "lt":
		return "harus lebih kecil dari " + fe.Param()
	case "len":
		return "panjang harus tepat " + fe.Param() + unitFor(fe)
	case "oneof":
		return "harus salah satu dari: " + strings.ReplaceAll(fe.Param(), " ", ", ")
	case "numeric", "number":
		return "harus berupa angka"
	default:
		return "tidak valid (" + fe.Tag() + ")"
	}
}

func unitFor(fe validator.FieldError) string {
	switch fe.Kind() {
	case reflect.String:
		return " karakter"
	case reflect.Slice, reflect.Array, reflect.Map:
		return " item"
	default:
		return ""
	}
}