package phone

import "testing"

func TestNormalizeBrazilianPhoneAddsCountryCodeAndPreservesProvidedCode(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
	}{
		{input: "(11) 99999-8888", want: "+5511999998888"},
		{input: "+55 11 3333-2222", want: "+551133332222"},
		{input: "5511999998888", want: "+5511999998888"},
	} {
		got, ok := NormalizeBrazilian(test.input)
		if !ok || got != test.want {
			t.Errorf("NormalizeBrazilian(%q) = %q, %v; want %q, true", test.input, got, ok, test.want)
		}
	}
}

func TestNormalizeBrazilianPhoneRejectsOtherExplicitInternationalCodes(t *testing.T) {
	for _, input := range []string{"+1 1234567890", "+44 20 1234 5678"} {
		if normalized, ok := NormalizeBrazilian(input); ok {
			t.Errorf("NormalizeBrazilian(%q) = %q, true; want rejection", input, normalized)
		}
	}
}
