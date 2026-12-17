// Package category is the admin-curated list of post categories.
package category

import (
	"context"
	"strings"

	"github.com/iBlog/iblog-ms-go-content/internal/domain/shared/errs"
)

type Category struct {
	ID   int64
	Name string
}

func New(name string) (Category, error) {
	name = strings.TrimSpace(name)
	if n := len([]rune(name)); n < 1 || n > 40 {
		return Category{}, errs.Invalid("category.name_length", "category name must be 1-40 characters")
	}
	return Category{Name: name}, nil
}

type Repository interface {
	Create(ctx context.Context, c Category) (Category, error)
	List(ctx context.Context) ([]Category, error)
	Exists(ctx context.Context, id int64) (bool, error)
	Delete(ctx context.Context, id int64) error
}
