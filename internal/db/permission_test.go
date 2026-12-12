package db

import (
	"reflect"
	"testing"
)

func TestNormalizePermissions(t *testing.T) {
	tests := []struct {
		name  string
		input []string
		want  []string
	}{
		{
			name:  "empty means no permission",
			input: nil,
			want:  []string{},
		},
		{
			name:  "duplicates are removed and order is canonical",
			input: []string{PermissionBookEdit, PermissionRead, PermissionCommentCreate, PermissionBookEdit},
			want:  []string{PermissionRead, PermissionBookEdit, PermissionCommentCreate},
		},
		{
			name:  "non-read permission implies read",
			input: []string{PermissionBookDelete},
			want:  []string{PermissionRead, PermissionBookDelete},
		},
		{
			name:  "book download implies read",
			input: []string{"book_download"},
			want:  []string{PermissionRead, "book_download"},
		},
		{
			name:  "read only",
			input: []string{PermissionRead},
			want:  []string{PermissionRead},
		},
		{
			name:  "unknown codes are ignored",
			input: []string{"unknown"},
			want:  []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NormalizePermissions(tt.input)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("NormalizePermissions(%v) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestValidatePermissions(t *testing.T) {
	if err := ValidatePermissions([]string{PermissionRead, "book_download", PermissionCommentDelete}); err != nil {
		t.Fatalf("valid permissions rejected: %v", err)
	}

	if err := ValidatePermissions([]string{"unknown"}); err == nil {
		t.Fatal("invalid permission accepted")
	}
}
