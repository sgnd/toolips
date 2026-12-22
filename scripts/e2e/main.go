// e2e checks the JSON that scripts/e2e.sh gets from the toolips binary. It
// is a Go program so the script needs no jq or Python on any system.
//
//	e2e result OK CODE SEEN < out.json   # one JSON object; ok is OK (true or false); error.code is CODE ("-" for none); the command id is added to SEEN
//	e2e missing SCHEMA SEEN              # print each command id of `toolips schema` (in SCHEMA) that SEEN lacks; exit 1 when one is missing
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout io.Writer) error {
	switch {
	case len(args) == 4 && args[0] == "result":
		id, err := checkResult(stdin, args[1], args[2])
		if err != nil {
			return err
		}
		return appendLine(args[3], id)
	case len(args) == 3 && args[0] == "missing":
		return missing(args[1], args[2], stdout)
	}
	return errors.New("usage: e2e result OK CODE SEEN | e2e missing SCHEMA SEEN")
}

// envelope is the part of every JSON answer of toolips that the check reads.
type envelope struct {
	OK      *bool  `json:"ok"`
	Command string `json:"command"`
	Error   *struct {
		Code string `json:"code"`
	} `json:"error"`
}

// checkResult reads exactly one JSON object from r and checks its ok and
// error.code. It returns the command id the object names.
func checkResult(r io.Reader, wantOK, wantCode string) (string, error) {
	if wantOK != "true" && wantOK != "false" {
		return "", fmt.Errorf("OK must be true or false, not %q", wantOK)
	}
	dec := json.NewDecoder(r)
	var e envelope
	if err := dec.Decode(&e); err != nil {
		return "", fmt.Errorf("the output is not JSON: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", errors.New("the output holds more than one JSON value")
	}
	if e.OK == nil {
		return "", errors.New("the output has no ok field")
	}
	if got := fmt.Sprint(*e.OK); got != wantOK {
		return "", fmt.Errorf("ok is %s, want %s", got, wantOK)
	}
	gotCode := "-"
	if e.Error != nil {
		gotCode = e.Error.Code
	}
	if gotCode != wantCode {
		return "", fmt.Errorf("error code is %s, want %s", gotCode, wantCode)
	}
	if e.Command == "" {
		return "", errors.New("the output names no command")
	}
	return e.Command, nil
}

func appendLine(path, line string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(f, line); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// missing prints the ids in the schema file that the seen file lacks.
func missing(schemaPath, seenPath string, stdout io.Writer) error {
	b, err := os.ReadFile(schemaPath)
	if err != nil {
		return err
	}
	var schema struct {
		Data struct {
			Commands []struct {
				ID string `json:"id"`
			} `json:"commands"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		return fmt.Errorf("%s: %v", schemaPath, err)
	}
	if len(schema.Data.Commands) == 0 {
		return fmt.Errorf("%s lists no commands", schemaPath)
	}
	seen := map[string]bool{}
	f, err := os.Open(seenPath)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		seen[strings.TrimSpace(sc.Text())] = true
	}
	if err := sc.Err(); err != nil {
		return err
	}
	var lost []string
	for _, c := range schema.Data.Commands {
		if !seen[c.ID] {
			lost = append(lost, c.ID)
			fmt.Fprintln(stdout, c.ID)
		}
	}
	if len(lost) > 0 {
		return fmt.Errorf("%d commands were not run", len(lost))
	}
	return nil
}
