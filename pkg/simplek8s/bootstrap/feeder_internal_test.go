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

package bootstrap

import (
	"testing"

	"github.com/simplek8s/simplek8s-init/pkg/linux/passwd"
)

func TestGetNextUID(t *testing.T) {
	// Occupy 1000..65533 so the allocator has to walk over the nobody range.
	nobodyUsers := make([]passwd.User, 0, 65533-1000)
	for uid := 1000; uid < 65534; uid++ {
		nobodyUsers = append(nobodyUsers, passwd.User{UID: uid})
	}
	systemUsers := make([]passwd.User, 999)
	for uid := 1; uid <= 999; uid++ {
		systemUsers[uid-1] = passwd.User{UID: uid}
	}

	tests := []struct {
		name     string
		users    []passwd.User
		isSystem bool
		want     int
	}{
		{
			name:     "system users start at 999, never root",
			users:    nil,
			isSystem: true,
			want:     999,
		},
		{
			name:     "system users go backward",
			users:    []passwd.User{{UID: 999}, {UID: 998}, {UID: 997}},
			isSystem: true,
			want:     996,
		},
		{
			name:     "root UID does not affect system range",
			users:    []passwd.User{{Name: "root", UID: 0}},
			isSystem: true,
			want:     999,
		},
		{
			name:     "normal users start at 1000",
			users:    nil,
			isSystem: false,
			want:     1000,
		},
		{
			name:     "normal users skip the nobody range",
			users:    nobodyUsers,
			isSystem: false,
			want:     65536,
		},
		{
			name:     "system users report exhausted range",
			users:    systemUsers,
			isSystem: true,
			want:     -1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := getNextUID(tt.users, tt.isSystem); got != tt.want {
				t.Fatalf("getNextUID() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestGetNextGIDReturnsExhausted(t *testing.T) {
	groups := make([]passwd.Group, 999)
	for gid := 1; gid <= 999; gid++ {
		groups[gid-1] = passwd.Group{GID: gid}
	}
	if got := getNextGID(groups, true); got != -1 {
		t.Fatalf("getNextGID() = %d, want -1 when system GIDs are exhausted", got)
	}
}

func TestGetUIDGIDFromString(t *testing.T) {
	groups := []passwd.Group{
		{Name: "staff", GID: 50},
		{Name: "alice", GID: 1000},
	}
	users := []passwd.User{
		{Name: "alice", UID: 1000, GID: 1000},
		{Name: "bob", UID: 1001, GID: 50},
	}

	tests := []struct {
		name   string
		owner  string
		uid    int
		gid    int
		wantOK bool
	}{
		{name: "numeric pair", owner: "1234:5678", uid: 1234, gid: 5678, wantOK: true},
		{name: "user and named group", owner: "bob:staff", uid: 1001, gid: 50, wantOK: true},
		{name: "user and own group", owner: "alice:alice", uid: 1000, gid: 1000, wantOK: true},
		// root is reserved: it resolves to 0:0 even though neither the
		// user nor the group is declared in these fixtures.
		{name: "root pair not declared", owner: "root:root", uid: 0, gid: 0, wantOK: true},
		{name: "root user with named group", owner: "root:staff", uid: 0, gid: 50, wantOK: true},
		{name: "declared user with root group", owner: "alice:root", uid: 1000, gid: 0, wantOK: true},
		{name: "name that only starts like root", owner: "roots:root", wantOK: false},
		{name: "user without group", owner: "alice", wantOK: false},
		{name: "numeric uid without group", owner: "1234", wantOK: false},
		{name: "three fields", owner: "1234:5678:9", wantOK: false},
		{name: "unknown user", owner: "nobodyatall", wantOK: false},
		{name: "unknown group", owner: "alice:nogroup", wantOK: false},
		{name: "negative uid", owner: "-1", wantOK: false},
		{name: "empty group", owner: "alice:", wantOK: false},
		{name: "empty owner", owner: "", wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uid, gid, ok := getUIDGIDFromString(tt.owner, groups, users)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v (uid=%d gid=%d)", ok, tt.wantOK, uid, gid)
			}
			if ok && (uid != tt.uid || gid != tt.gid) {
				t.Fatalf("got %d:%d, want %d:%d", uid, gid, tt.uid, tt.gid)
			}
		})
	}
}

func TestGetBytesFromEncoding(t *testing.T) {
	str := func(s string) *string { return &s }

	got, err := getBytesFromEncoding(nil, str("plain"))
	if err != nil || string(got) != "plain" {
		t.Fatalf("plain content = %q, %v", got, err)
	}

	got, err = getBytesFromEncoding(str("b64"), str("SGVsbG8="))
	if err != nil || string(got) != "Hello" {
		t.Fatalf("b64 content = %q, %v", got, err)
	}

	if _, err := getBytesFromEncoding(str("base64"), str("SGVsbG8=")); err == nil {
		t.Fatal("expected an error for an unsupported encoding")
	}
}
