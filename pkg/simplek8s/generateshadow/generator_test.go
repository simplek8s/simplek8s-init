// Copyright 2025 José Luis Salvador Rufo <salvador.joseluis@gmail.com>
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package generateshadow_test

import (
	"os"
	"strings"
	"testing"

	"github.com/simplek8s/simplek8s-init/pkg/simplek8s/generateshadow"
)

func TestGenerateWordPassphraseBounds(t *testing.T) {
	if _, err := generateshadow.GenerateWordPassphrase(0); err == nil {
		t.Fatal("expected an error for zero words")
	}
	if _, err := generateshadow.GenerateWordPassphrase(1 << 20); err == nil {
		t.Fatal("expected an error for more words than the list holds")
	}

	if _, err := generateshadow.GenerateWordPassphrase(4); err != nil {
		t.Fatal(err)
	}
}

// wordlist loads the same file generator.go embeds, so passphrases are checked
// against the real entries instead of a copy.
func wordlist(t *testing.T) map[string]bool {
	t.Helper()

	raw, err := os.ReadFile("eff_large_wordlist.txt")
	if err != nil {
		t.Fatal(err)
	}

	words := make(map[string]bool)
	for _, word := range strings.Fields(string(raw)) {
		words[word] = true
	}
	return words
}

// splitsInto reports whether s is exactly n distinct wordlist entries joined by
// "-". Entries such as "t-shirt" carry hyphens themselves, so the separator
// cannot be recovered by splitting: every hyphen is a boundary candidate and
// the parse has to be searched.
func splitsInto(s string, words map[string]bool, n int) bool {
	return splitsFrom(s, words, n, make(map[string]bool, n))
}

func splitsFrom(s string, words map[string]bool, n int, used map[string]bool) bool {
	if n == 0 {
		return s == ""
	}

	for i := 0; i <= len(s); i++ {
		if i < len(s) && s[i] != '-' {
			continue
		}
		word := s[:i]
		if !words[word] || used[word] {
			continue
		}

		used[word] = true
		rest := ""
		if i < len(s) {
			rest = s[i+1:]
		}
		if splitsFrom(rest, words, n-1, used) {
			return true
		}
		delete(used, word)
	}
	return false
}

func TestGenerateWordPassphraseWords(t *testing.T) {
	words := wordlist(t)

	for i := 0; i < 20; i++ {
		got, err := generateshadow.GenerateWordPassphrase(4)
		if err != nil {
			t.Fatal(err)
		}
		if !splitsInto(got, words, 4) {
			t.Fatalf("passphrase %q is not 4 distinct wordlist entries joined by %q", got, "-")
		}
	}
}

// TestGenerateWordPassphraseHyphenatedWords asks for the whole wordlist, which
// forces the hyphenated entries ("t-shirt", "yo-yo", ...) into one passphrase:
// a joiner that dropped or double counted their hyphens would change the length.
func TestGenerateWordPassphraseHyphenatedWords(t *testing.T) {
	words := wordlist(t)

	got, err := generateshadow.GenerateWordPassphrase(len(words))
	if err != nil {
		t.Fatal(err)
	}

	letters, inWord := 0, 0
	for word := range words {
		letters += len(word)
		inWord += strings.Count(word, "-")
	}
	if want := letters + len(words) - 1; len(got) != want {
		t.Fatalf("len(passphrase) = %d, want %d", len(got), want)
	}
	if want, have := len(words)-1+inWord, strings.Count(got, "-"); have != want {
		t.Fatalf("passphrase has %d hyphens, want %d", have, want)
	}
}
