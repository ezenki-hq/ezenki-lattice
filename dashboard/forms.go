package dashboard

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

type fieldErrors map[string]string

func formValue(r *http.Request, key string) string { return strings.TrimSpace(r.PostForm.Get(key)) }

func parsePostedForm(r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	return nil
}

func validateAccountFields(email, name string) fieldErrors {
	errors := fieldErrors{}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || strings.Count(email, "@") != 1 || strings.ContainsAny(email, "\r\n") {
		errors["email"] = "Enter a valid email address."
	}
	if strings.TrimSpace(name) == "" || len(name) > 255 {
		errors["name"] = "Enter a name with at most 255 bytes."
	}
	return errors
}

func validatePassword(password, confirmation string) fieldErrors {
	errors := fieldErrors{}
	if password == "" || len(password) > 1024 {
		errors["password"] = "Enter a password of at most 1024 bytes."
	}
	if password != confirmation {
		errors["confirm_password"] = "The passwords do not match."
	}
	return errors
}

func mergeFieldErrors(target fieldErrors, source fieldErrors) {
	for key, value := range source {
		target[key] = value
	}
}

func adminInputErrors(err error) fieldErrors {
	if !errors.Is(err, admin.ErrInvalidInput) {
		return nil
	}
	return fieldErrors{"form": "Check the submitted administrator details."}
}
