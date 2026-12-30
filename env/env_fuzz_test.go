package env

import "testing"

func FuzzParseEnvContent(f *testing.F) {
	seeds := []string{
		"KEY=value\n",
		"export KEY=value\n",
		"KEY=\"line1\\nline2\"\n",
		"KEY='single'\n",
		"KEY='it\\'s'\n",
		"KEY = val1 = val2 = val3\n",
		"  # comment\nKEY=value\n",
		"INVALID_LINE\n",
		"",
		"export \n",
		"KEY\n",
		"KEY=\"unterminated\n",
		"=value\n",
		"export A=1\nB=2\n",
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, input string) {
		entries, err := parseEnvContent(input)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if !keyPattern.MatchString(entry.key) {
				t.Fatalf("parser returned invalid key without error: %q", entry.key)
			}
		}
	})
}
