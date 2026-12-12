package expenses

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"barbershop-app/backend/internal/auth"
	"barbershop-app/backend/internal/entitlements"

	"github.com/google/uuid"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

var (
	errForbidden               = errors.New("expenses are outside the principal's scope")
	errInvalidRequest          = errors.New("invalid expense request")
	errInvalidCategoryName     = errors.New("invalid expense category name")
	errInvalidCategoryStatus   = errors.New("invalid expense category status")
	errCategoryNameUnavailable = errors.New("expense category name is already in use")
	errCategoryNotFound        = errors.New("expense category not found")
)

// category is a default category, identified by its code, or one the establishment created.
type category struct {
	DefaultCode string // Empty for a custom category.
	ID          uuid.UUID
	Name        string
	Active      bool
}

type categoryList struct {
	Categories []category
	CanWrite   bool
}

// categoryName carries the displayed name and the key that makes it unique.
type categoryName struct {
	Display string
	Key     string
}

type categoryChange struct {
	Name   *string
	Active *bool
}

type categoryStore interface {
	defaultCategories(context.Context) ([]category, error)
	customCategories(context.Context, uuid.UUID) ([]category, error)
	createCategory(context.Context, uuid.UUID, categoryName) (category, error)
	updateCategory(context.Context, uuid.UUID, uuid.UUID, *categoryName, *bool) (category, error)
}

type writeEntitlements interface {
	RequireWrite(context.Context, string) error
}

type CategoryService struct {
	store  categoryStore
	writes writeEntitlements
}

func NewCategoryService(store categoryStore, writes writeEntitlements) *CategoryService {
	return &CategoryService{store: store, writes: writes}
}

// list stays available in read-only mode and reports whether the categories can be changed.
func (service *CategoryService) list(ctx context.Context, principal auth.Principal) (categoryList, error) {
	tenant, err := ownerTenant(principal)
	if err != nil {
		return categoryList{}, err
	}
	writeErr := service.writes.RequireWrite(ctx, principal.EstablishmentID)
	if writeErr != nil && !errors.Is(writeErr, entitlements.ErrReadOnly) {
		return categoryList{}, writeErr
	}
	categories, err := service.store.defaultCategories(ctx)
	if err != nil {
		return categoryList{}, err
	}
	custom, err := service.store.customCategories(ctx, tenant)
	if err != nil {
		return categoryList{}, err
	}
	return categoryList{Categories: append(categories, custom...), CanWrite: writeErr == nil}, nil
}

func (service *CategoryService) create(ctx context.Context, principal auth.Principal, value string) (category, error) {
	tenant, err := ownerTenant(principal)
	if err != nil {
		return category{}, err
	}
	name, err := normalizeCategoryName(value)
	if err != nil {
		return category{}, err
	}
	if err := service.writes.RequireWrite(ctx, principal.EstablishmentID); err != nil {
		return category{}, err
	}
	if err := service.requireCustomName(ctx, name); err != nil {
		return category{}, err
	}
	return service.store.createCategory(ctx, tenant, name)
}

func (service *CategoryService) update(ctx context.Context, principal auth.Principal, id uuid.UUID, change categoryChange) (category, error) {
	tenant, err := ownerTenant(principal)
	if err != nil {
		return category{}, err
	}
	if change.Name == nil && change.Active == nil {
		return category{}, errInvalidRequest
	}
	var name *categoryName
	if change.Name != nil {
		normalized, err := normalizeCategoryName(*change.Name)
		if err != nil {
			return category{}, err
		}
		name = &normalized
	}
	if err := service.writes.RequireWrite(ctx, principal.EstablishmentID); err != nil {
		return category{}, err
	}
	if name != nil {
		if err := service.requireCustomName(ctx, *name); err != nil {
			return category{}, err
		}
	}
	return service.store.updateCategory(ctx, tenant, id, name, change.Active)
}

// requireCustomName refuses the names of default categories, which live in their own table and never change.
// The database refuses names already used by the establishment.
func (service *CategoryService) requireCustomName(ctx context.Context, name categoryName) error {
	defaults, err := service.store.defaultCategories(ctx)
	if err != nil {
		return err
	}
	for _, item := range defaults {
		if categoryNameKey(item.Name) == name.Key {
			return errCategoryNameUnavailable
		}
	}
	return nil
}

func normalizeCategoryName(value string) (categoryName, error) {
	if !utf8.ValidString(value) {
		return categoryName{}, errInvalidCategoryName
	}
	value = norm.NFC.String(strings.TrimSpace(value))
	if value == "" || strings.ContainsRune(value, 0) || utf8.RuneCountInString(value) > MaxCategoryNameCodePoints {
		return categoryName{}, errInvalidCategoryName
	}
	return categoryName{Display: value, Key: categoryNameKey(value)}, nil
}

// categoryNameKey ignores case and how accents are encoded. Folding can decompose a character again.
func categoryNameKey(name string) string {
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(name)))
}

// ownerTenant returns the establishment of an owner. Expenses are never exposed to professionals.
func ownerTenant(principal auth.Principal) (uuid.UUID, error) {
	tenant, err := uuid.Parse(principal.EstablishmentID)
	if err != nil || principal.Role != "owner" || principal.PasswordChangeRequired {
		return uuid.Nil, errForbidden
	}
	return tenant, nil
}
