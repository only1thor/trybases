package services

import (
	"testing"
)

func TestValidateServiceName(t *testing.T) {
	t.Parallel()

	valid := []string{
		"myapp",
		"my-app",
		"a",
		"app123",
		"123app",
		"a-b-c",
	}
	for _, name := range valid {
		t.Run("valid/"+name, func(t *testing.T) {
			t.Parallel()
			if err := ValidateServiceName(name); err != nil {
				t.Errorf("ValidateServiceName(%q) = %v, want nil", name, err)
			}
		})
	}

	invalid := []string{
		"",
		"-leadinghyphen",
		"trailinghyphen-",
		"UPPERCASE",
		"has space",
		"has.dot",
		"has_underscore",
		"special!char",
		"a/b",
		"'; alert('xss'); //",
		string(make([]byte, 64)), // 64 chars, over limit
	}
	for _, name := range invalid {
		label := name
		if len(label) > 20 {
			label = label[:20] + "..."
		}
		t.Run("invalid/"+label, func(t *testing.T) {
			t.Parallel()
			if err := ValidateServiceName(name); err == nil {
				t.Errorf("ValidateServiceName(%q) = nil, want error", name)
			}
		})
	}
}
