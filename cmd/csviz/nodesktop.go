//go:build !desktop

package main

import (
	"errors"

	"csviz/internal/model"
)

func runApp(*model.Model) error {
	return errors.New("this csviz was built without desktop support; build it with `make app`, or use `csviz serve`")
}
