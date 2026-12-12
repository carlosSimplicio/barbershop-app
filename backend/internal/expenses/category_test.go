package expenses

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeCategoryNameIgnoresCaseAndAccentEncoding(t *testing.T) {
	reference, err := normalizeCategoryName("Manutenção")
	if err != nil || reference.Display != "Manutenção" {
		t.Fatalf("name = %+v, error = %v", reference, err)
	}
	for _, value := range []string{"manutenção", " MANUTENÇÃO ", "Manutenção"} {
		name, err := normalizeCategoryName(value)
		if err != nil || name.Key != reference.Key {
			t.Errorf("%q: name = %+v, error = %v", value, name, err)
		}
	}
	if other, err := normalizeCategoryName("Manutencao"); err != nil || other.Key == reference.Key {
		t.Errorf("unaccented name must stay distinct: %+v, error = %v", other, err)
	}
}

func TestNormalizeCategoryNameEnforcesLimits(t *testing.T) {
	if _, err := normalizeCategoryName(strings.Repeat("á", MaxCategoryNameCodePoints)); err != nil {
		t.Errorf("longest name refused: %v", err)
	}
	for _, value := range []string{"", " \t", "a\x00", "\xff", strings.Repeat("á", MaxCategoryNameCodePoints+1)} {
		if _, err := normalizeCategoryName(value); !errors.Is(err, errInvalidCategoryName) {
			t.Errorf("%q: error = %v", value, err)
		}
	}
}
