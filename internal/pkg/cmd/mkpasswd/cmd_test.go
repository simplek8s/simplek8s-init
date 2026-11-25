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

package mkpasswd

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/tredoe/osutil/user/crypt/sha512_crypt"
)

func TestCmdFnRandomHashesGeneratedPassword(t *testing.T) {
	oldArgs := os.Args
	oldStdin := os.Stdin
	oldStdout := os.Stdout
	t.Cleanup(func() {
		os.Args = oldArgs
		os.Stdin = oldStdin
		os.Stdout = oldStdout
	})

	// Non-terminal stdin, so CmdFn reads it and takes the -r branch.
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdinW.Close()
	os.Stdin = stdinR
	t.Cleanup(func() { stdinR.Close() })

	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = stdoutW

	os.Args = []string{"mkpasswd", "-r"}
	if err := CmdFn(); err != nil {
		t.Fatal(err)
	}

	stdoutW.Close()
	out, err := io.ReadAll(stdoutR)
	stdoutR.Close()
	if err != nil {
		t.Fatal(err)
	}

	var plain, hashed string
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "Plain: "):
			plain = strings.TrimPrefix(line, "Plain: ")
		case strings.HasPrefix(line, "Hashed: "):
			hashed = strings.TrimPrefix(line, "Hashed: ")
		}
	}
	if plain == "" || hashed == "" {
		t.Fatalf("missing plain/hashed output: %q", out)
	}

	parts := strings.Split(hashed, "$")
	if len(parts) != 4 || parts[1] != "6" {
		t.Fatalf("unexpected hash format: %q", hashed)
	}
	salt := "$" + parts[1] + "$" + parts[2] + "$"
	got, err := sha512_crypt.New().Generate([]byte(plain), []byte(salt))
	if err != nil {
		t.Fatal(err)
	}
	if got != hashed {
		t.Fatalf("hash does not match the printed plain password\nplain:  %q\nhashed: %s\nwant:   %s", plain, hashed, got)
	}
}
