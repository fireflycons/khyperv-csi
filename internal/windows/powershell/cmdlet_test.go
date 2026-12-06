//go:build windows

package powershell

import (
	"strings"
	"unicode"
)

func (s *PowershellTestSuite) TestErrUnsupportedDataType() {

	err1 := &ErrUnsupportedDataType{Message: "foo"}

	s.Require().ErrorIs(err1, &ErrUnsupportedDataType{})
}

func (s *PowershellTestSuite) TestFormatString() {

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "plain", input: "pv-1", want: "'pv-1'"},
		{name: "empty", input: "", want: "''"},
		{name: "space", input: "a b", want: "'a b'"},
		{name: "subexpression", input: "$(calc)", want: "'$(calc)'"},
		{name: "variable", input: "$env:PATH", want: "'$env:PATH'"},
		{name: "backtick", input: "a`nb", want: "'a`nb'"},
		{name: "double quote", input: `a"b`, want: `'a"b'`},
		{name: "single quote", input: "a'b", want: "'a''b'"},
		{name: "quote breakout", input: "x'; calc; '", want: "'x''; calc; '''"},
		{name: "left single quotation mark", input: "a\u2018b", want: "'a\u2018\u2018b'"},
		{name: "right single quotation mark breakout", input: "x\u2019; calc; \u2019", want: "'x\u2019\u2019; calc; \u2019\u2019'"},
		{name: "single low-9 quotation mark", input: "a\u201Ab", want: "'a\u201A\u201Ab'"},
		{name: "single high-reversed-9 quotation mark", input: "a\u201Bb", want: "'a\u201B\u201Bb'"},
		{name: "double quotation marks are literal", input: "a\u201Cb\u201D", want: "'a\u201Cb\u201D'"},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			s.Require().Equal(test.want, formatString(test.input))
		})
	}
}

// TestFormatStringRoundTrip passes each value as a cmdlet argument through the
// runner and checks that nothing in it is executed or expanded. Each attempt to
// inject a command would print "injected" on a line of its own.
//
// ASCII values must come back unchanged. The shell's stdin encoding is not set,
// so non-ASCII values may be decoded differently; for those, only the absence
// of injection is checked. A mis-decoded character cannot become an ASCII quote.
func (s *PowershellTestSuite) TestFormatStringRoundTrip() {

	const injected = "injected"

	inputs := []string{
		"pv-1",
		"$(Write-Output injected)",
		"$env:PATH",
		"a`tb",
		`a"b`,
		"x'; Write-Output injected; '",
		"x’; Write-Output injected; ’",
		"x‘; Write-Output injected; ‛",
	}

	for _, input := range inputs {
		s.Run(input, func() {
			out, err := s.runner.RunWithResult(
				NewCmdlet("Write-Output", map[string]any{"InputObject": input}),
			)
			s.Require().NoError(err)

			for line := range strings.Lines(out) {
				s.Require().NotEqual(injected, strings.TrimSpace(line), "command was injected")
			}

			if isASCII(input) {
				s.Require().Equal(input, out)
			}
		})
	}
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] > unicode.MaxASCII {
			return false
		}
	}
	return true
}

func (s *PowershellTestSuite) TestBuildCmdlet() {

	tests := []struct {
		cmdlet      string
		args        map[string]any
		expectOneOf []string // Map to allow for unordered args
	}{
		{
			cmdlet: "Get-ChildItem",
			args: map[string]any{
				"Recurse": nil,
				"Path":    "C:\\Windows",
			},
			expectOneOf: []string{
				`Get-ChildItem -Recurse -Path 'C:\Windows'`,
				`Get-ChildItem -Path 'C:\Windows' -Recurse`,
			},
		},
		{
			cmdlet: "Get-Foo",
			args: map[string]any{
				"-MultiString": []string{
					"a",
					"b",
					"c",
				},
			},
			expectOneOf: []string{
				"Get-Foo -MultiString 'a','b','c'",
			},
		},
		{
			cmdlet: "Get-Foo",
			args: map[string]any{
				"-Int": 1,
			},
			expectOneOf: []string{
				"Get-Foo -Int 1",
			},
		},
		{
			cmdlet: "Get-Foo",
			args: map[string]any{
				"-MultiInt": []int{
					1,
					2,
					3,
				},
			},
			expectOneOf: []string{
				"Get-Foo -MultiInt 1,2,3",
			},
		},
		{
			cmdlet: "Get-Foo",
			args: map[string]any{
				"-MultiInt64": []int64{
					1,
					2,
					3,
				},
			},
			expectOneOf: []string{
				"Get-Foo -MultiInt64 1,2,3",
			},
		},
		{
			cmdlet: "Get-Foo",
			args: map[string]any{
				"-F64": 1.2,
			},
			expectOneOf: []string{
				"Get-Foo -F64 1.2",
			},
		},
		{
			cmdlet: "Get-Foo",
			args: map[string]any{
				"-Bool": true,
			},
			expectOneOf: []string{
				"Get-Foo -Bool $true",
			},
		},
		{
			cmdlet: "Get-Foo",
			args: map[string]any{
				"MultiFloat": []float32{
					1.2,
					2,
					3,
				},
			},
			expectOneOf: []string{
				"Get-Foo -MultiFloat 1.2,2,3",
			},
		},
		{
			cmdlet: "Get-Foo",
			args: map[string]any{
				"-Names": []string{
					"a'b",
					"$(calc)",
				},
			},
			expectOneOf: []string{
				"Get-Foo -Names 'a''b','$(calc)'",
			},
		},
	}

	for _, test := range tests {
		s.Run(test.expectOneOf[0], func() {
			c, err := buildCmdlet(test.cmdlet, test.args)
			s.Require().NoError(err)
			s.Require().Contains(test.expectOneOf, c)
		})
	}
}
