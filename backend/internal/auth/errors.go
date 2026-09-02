package auth

import (
	"errors"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

func isEmailTaken(err error) bool    { return errors.Is(err, domain.ErrEmailTaken) }
func isUsernameTaken(err error) bool { return errors.Is(err, domain.ErrUsernameTaken) }
