package usecase

import "net/http"

func HTTPStatus(err error) int { // want `do not map HTTP status codes in HTTPStatus inside domain/app/usecase`
	if err != nil {
		return http.StatusInternalServerError // want `do not reference net/http\.StatusInternalServerError inside domain/app/usecase`
	}
	return http.StatusOK // want `do not reference net/http\.StatusOK inside domain/app/usecase`
}
