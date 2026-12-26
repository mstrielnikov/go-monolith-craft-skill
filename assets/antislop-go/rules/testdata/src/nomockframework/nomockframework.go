package nomockframework

import (
	"github.com/stretchr/testify/mock" // want `replace mocking/monkey-patching package`
)

type FakeRepo struct {
	mock.Mock
}
