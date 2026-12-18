package services

import (
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestObjectKeyNestsUnderDirPrefixAndUUID(t *testing.T) {
	id := uuid.MustParse("11111111-2222-3333-4444-555555555555")

	if got, want := objectKey("", id, "a.txt"), id.String()+"/a.txt"; got != want {
		t.Errorf("root key = %q, want %q", got, want)
	}
	if got, want := objectKey("docs/sub", id, "a.txt"), "docs/sub/"+id.String()+"/a.txt"; got != want {
		t.Errorf("nested key = %q, want %q", got, want)
	}
}

func TestSanitizeKeySegmentStripsSeparators(t *testing.T) {
	if got := sanitizeKeySegment("../evil/name\\x"); strings.ContainsAny(got, "/\\") {
		t.Errorf("sanitized name %q still contains a separator", got)
	}
	if got := sanitizeKeySegment("   "); got != "file" {
		t.Errorf("blank name = %q, want fallback %q", got, "file")
	}
}

func TestCleanRelPathDropsUnsafeSegments(t *testing.T) {
	got := cleanRelPath("top/./x/../y//z")
	want := []string{"top", "x", "y", "z"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cleanRelPath = %v, want %v", got, want)
	}
}
