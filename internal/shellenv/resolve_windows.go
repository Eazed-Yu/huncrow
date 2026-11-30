package shellenv

import (
	"context"
	"os"
)

func resolve(context.Context) ([]string, error) {
	return os.Environ(), nil
}
