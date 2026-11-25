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

// Package generateshadow creates a hashed password for use in Linux systems.
package generateshadow

import (
	"crypto/rand"
	_ "embed"
	"fmt"
	"io"
	"math/big"
	"strings"

	"github.com/simplek8s/simplek8s-init/pkg/simplek8s"

	"github.com/tredoe/osutil/user/crypt/sha512_crypt"
)

//go:embed eff_large_wordlist.txt
var effWordlist string

// wordList holds the words of the EFF Diceware wordlist, one per line.
var wordList = strings.Split(strings.TrimSpace(effWordlist), "\n")

func randChoose(list []string) (string, error) {
	idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(list))))
	if err != nil {
		return "", err
	}
	return list[idx.Int64()], nil
}

// GenerateWordPassphrase builds a passphrase of n distinct real words chosen
// from the embedded EFF Diceware wordlist (xkcd.com/936 style).
//
// Words are joined with "-" and never repeat within the same passphrase.
func GenerateWordPassphrase(n int) (string, error) {
	if n <= 0 || n > len(wordList) {
		return "", fmt.Errorf("cannot choose %d words from a %d word list", n, len(wordList))
	}

	chosen := make([]string, n)
	used := make(map[string]bool, n)
	for i := range chosen {
		for {
			w, err := randChoose(wordList)
			if err != nil {
				return "", err
			}
			if !used[w] {
				used[w] = true
				chosen[i] = w
				break
			}
		}
	}
	return strings.Join(chosen, "-"), nil
}

// GenerateSalt creates a random salt up to 16 characters using the same alphabet as /etc/shadow
func GenerateSalt() (string, error) {
	const saltChars = "./0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	buf := make([]byte, 16)
	_, err := io.ReadFull(rand.Reader, buf)
	if err != nil {
		return "", err
	}
	for i := range buf {
		buf[i] = saltChars[int(buf[i])%len(saltChars)]
	}
	return string(buf), nil
}

func GenerateShadowPassword(password string) (string, error) {
	salt, err := GenerateSalt()
	if err != nil {
		return "", fmt.Errorf("cannot generate salt: %w", err)
	}

	salt = fmt.Sprintf("$6$%s$", salt)

	pwdBytes := []byte(password)
	defer clear(pwdBytes)
	saltBytes := []byte(salt)
	defer clear(saltBytes)

	crypter := sha512_crypt.New()
	hash, err := crypter.Generate(pwdBytes, saltBytes)
	clear(pwdBytes)
	clear(saltBytes)
	if err != nil {
		return "", fmt.Errorf("cannot generate hash: %w", err)
	}

	return hash, nil
}

// GeneratePwd generates a secure password: four distinct, unrelated real
// words from the EFF Diceware wordlist, joined with "-".
func GeneratePwd() (string, error) {
	return GenerateWordPassphrase(4)
}

// Generates a password.
// defaultPwd will be used when debug is true.
func GeneratePwdWithDefault(defaultPwd string) (plain string, hashed string, err error) {
	if !simplek8s.IsDebug() {
		defaultPwd, err = GeneratePwd()
		if err != nil {
			return "", "", err
		}
	}

	hash, err := GenerateShadowPassword(defaultPwd)
	if err != nil {
		return "", "", fmt.Errorf("cannot generate password: %w", err)
	}

	return defaultPwd, hash, nil
}
