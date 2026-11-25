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

package udev

import (
	"errors"
	"testing"
)

func TestPopulateDevCachesSuccessAndRetriesFailure(t *testing.T) {
	origFn := populateDevFn
	origPopulated := populated
	t.Cleanup(func() {
		populateDevFn = origFn
		populated = origPopulated
	})

	calls := 0
	fail := true
	populateDevFn = func() error {
		calls++
		if fail {
			return errors.New("boom")
		}
		return nil
	}
	populated = false

	if err := PopulateDev(); err == nil {
		t.Fatal("expected the first failure to be returned")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}

	// A failure is not cached: the next call retries.
	if err := PopulateDev(); err == nil {
		t.Fatal("expected the retry to fail too")
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}

	fail = false
	if err := PopulateDev(); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}

	// A success is cached.
	if err := PopulateDev(); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d after cached success, want 3", calls)
	}
}
