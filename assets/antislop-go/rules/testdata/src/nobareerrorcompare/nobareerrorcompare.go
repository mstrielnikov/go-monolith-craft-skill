package nobareerrorcompare

import "errors"

var ErrNotFound = errors.New("not found")

type DomainError struct {
	Slug string
}

func (e *DomainError) Error() string { return e.Slug }

func BadChecks(err error) bool {
	if err == ErrNotFound { // want `use errors.Is instead of direct error comparison`
		return true
	}
	if err != ErrNotFound { // want `use errors.Is instead of direct error comparison`
		return false
	}
	if _, ok := err.(*DomainError); ok { // want `use errors.As instead of direct type assertion on error`
		return true
	}
	return false
}

func GoodChecks(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrNotFound) {
		return true
	}
	var domErr *DomainError
	return errors.As(err, &domErr)
}
