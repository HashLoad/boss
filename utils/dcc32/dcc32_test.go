//nolint:testpackage // Testing internal functions
package dcc32

import (
	"testing"
)

// TestGetDcc32DirByCmd tests the dcc32 directory detection.
func TestGetDcc32DirByCmd(_ *testing.T) {
	// This function calls system command "where dcc32"
	// On non-Windows or without Delphi, it will return empty
	// Just ensure it doesn't panic
	result := GetDcc32DirByCmd()

	// Result depends on system - just verify it's a slice
	_ = result
}

// TestParseWhereOutput tests the parsing of `where dcc32` output.
func TestParseWhereOutput(t *testing.T) {
	testCases := []struct {
		name     string
		input    string
		expected []string
	}{
		{
			name:     "empty output",
			input:    "",
			expected: []string{},
		},
		{
			name:     "single path",
			input:    `C:\Program Files\Embarcadero\Studio\22.0\bin\dcc32.exe` + "\n",
			expected: []string{`C:\Program Files\Embarcadero\Studio\22.0\bin\dcc32.exe`},
		},
		{
			name:     "multiple paths",
			input:    `C:\path1\dcc32.exe` + "\n" + `C:\path2\dcc32.exe` + "\n",
			expected: []string{`C:\path1\dcc32.exe`, `C:\path2\dcc32.exe`},
		},
		{
			name:     "crlf line breaks",
			input:    `C:\path1\dcc32.exe` + "\r\n" + `C:\path2\dcc32.exe` + "\r\n",
			expected: []string{`C:\path1\dcc32.exe`, `C:\path2\dcc32.exe`},
		},
		{
			name:     "tabs and carriage returns",
			input:    `C:\path1\dcc32.exe` + "\r\n\t" + `C:\path2\dcc32.exe` + "\r\n",
			expected: []string{`C:\path1\dcc32.exe`, `C:\path2\dcc32.exe`},
		},
		{
			// Regression: bare \r separators used to be deleted before
			// splitting, fusing two paths into one entry that became a
			// corrupt stored Delphi path.
			name: "bare carriage return separators stay separate",
			input: `C:\Program Files (x86)\Embarcadero\Studio\37.0\bin\dcc32.EXE` +
				"\r" + `C:\Program Files (x86)\Embarcadero\Studio\37.0\bin64\dcc32.exe` + "\r",
			expected: []string{
				`C:\Program Files (x86)\Embarcadero\Studio\37.0\bin\dcc32.EXE`,
				`C:\Program Files (x86)\Embarcadero\Studio\37.0\bin64\dcc32.exe`,
			},
		},
		{
			name:     "blank lines are skipped",
			input:    "\n" + `C:\path1\dcc32.exe` + "\n\n",
			expected: []string{`C:\path1\dcc32.exe`},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseWhereOutput(tc.input)
			if len(got) != len(tc.expected) {
				t.Fatalf("parseWhereOutput() = %q, want %q", got, tc.expected)
			}
			for i := range got {
				if got[i] != tc.expected[i] {
					t.Errorf("parseWhereOutput()[%d] = %q, want %q", i, got[i], tc.expected[i])
				}
			}
		})
	}
}
