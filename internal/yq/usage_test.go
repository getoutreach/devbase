// Copyright 2026 Outreach Corporation. Licensed under the Apache License 2.0.

// Description: Tests that keep the usage text in step with yqFlags.

package yq

import (
	"reflect"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

// helpLongName returns the "--long" name (without the dashes) in a
// flagHelp spelling such as "-r, --raw-output" or "--arg NAME VALUE".
func helpLongName(spelling string) string {
	for field := range strings.FieldsSeq(spelling) {
		if name, ok := strings.CutPrefix(strings.TrimSuffix(field, ","), "--"); ok {
			return name
		}
	}
	return ""
}

// longFlagArgs returns argv that sets the yqFlags field tagged with
// long, giving it as many dummy arguments as its type needs.
func longFlagArgs(t *testing.T, long string) []string {
	t.Helper()

	for field := range reflect.TypeFor[yqFlags]().Fields() {
		if field.Tag.Get("long") != long {
			continue
		}
		switch field.Type.Kind() { //nolint:exhaustive // Why: yqFlags only uses these kinds.
		case reflect.Map:
			return []string{"--" + long, "n", "v"}
		case reflect.String, reflect.Pointer:
			return []string{"--" + long, "1"}
		default:
			return []string{"--" + long}
		}
	}
	t.Fatalf("no yqFlags field has long tag %q", long)
	return nil
}

// TestFlagHelps_CoverImplementedFlags confirms the usage text documents
// every implemented flag, and only flags that exist. A recognized-but-
// deferred flag is not implemented, so it must stay out.
func TestFlagHelps_CoverImplementedFlags(t *testing.T) {
	// Alternate spellings of a flag that is documented under its main one.
	aliases := map[string]bool{"yml-output": true, "yml-roundtrip": true, "indentless": true}

	helped := map[string]bool{}
	for _, h := range flagHelps {
		helped[helpLongName(h.spelling)] = true
	}

	for field := range reflect.TypeFor[yqFlags]().Fields() {
		long, ok := field.Tag.Lookup("long")
		if !ok || aliases[long] {
			continue
		}
		flags, _, err := parseYqFlags(append(longFlagArgs(t, long), "."))
		assert.NilError(t, err)
		implemented := flags.Validate() == nil
		assert.Equal(t, helped[long], implemented, "--%s: documented=%t, implemented=%t", long, helped[long], implemented)
		delete(helped, long)
	}
	assert.Equal(t, len(helped), 0, "usage text lists flags that do not exist: %v", helped)
}

// TestFlagHelps_YAMLOnlyMatchesTOMLValidation confirms the usage text
// for `devbase tomlq` leaves out exactly the documented flags that
// validateTOML rejects.
func TestFlagHelps_YAMLOnlyMatchesTOMLValidation(t *testing.T) {
	for _, h := range flagHelps {
		long := helpLongName(h.spelling)
		flags, _, err := parseYqFlags(append(longFlagArgs(t, long), "."))
		assert.NilError(t, err)
		rejected := validateTOML(flags) != nil
		assert.Equal(t, h.yamlOnly, rejected, "--%s: yamlOnly=%t, rejected by tomlq=%t", long, h.yamlOnly, rejected)
	}
}
