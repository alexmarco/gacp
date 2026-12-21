package protocol

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const vectorsDir = "../../conformance/vectors"

// TestConformanceVectors checks the vectors in conformance/vectors: the ones
// under valid/ must be accepted and the ones under invalid/ rejected.
func TestConformanceVectors(t *testing.T) {
	suites := []struct {
		dir      string
		validate func([]byte) error
		valid    bool
	}{
		{"valid", ValidateMessage, true},
		{"invalid", ValidateMessage, false},
		{"registry/valid", ValidateRegistryDocument, true},
		{"registry/invalid", ValidateRegistryDocument, false},
	}
	for _, suite := range suites {
		files, err := filepath.Glob(filepath.Join(vectorsDir, suite.dir, "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Fatalf("no vectors found in %s", suite.dir)
		}
		for _, file := range files {
			t.Run(suite.dir+"/"+filepath.Base(file), func(t *testing.T) {
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				err = suite.validate(data)
				switch {
				case suite.valid && err != nil:
					t.Errorf("expected valid, got %v", err)
				case !suite.valid && err == nil:
					t.Error("expected a validation error")
				case !suite.valid:
					t.Logf("rejected: %v", err)
				}
			})
		}
	}
}

func readVector(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(vectorsDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func codeOf(err error) Code {
	var protocolError *Error
	if errors.As(err, &protocolError) {
		return protocolError.Code
	}
	return ""
}

func TestValidateMessageSerializationRules(t *testing.T) {
	valid := readVector(t, "valid/request.json")
	cases := []struct {
		name string
		data []byte
		code Code
	}{
		{"byte order mark", append([]byte{0xEF, 0xBB, 0xBF}, valid...), ErrInvalidMessage},
		{"carriage returns", []byte(strings.ReplaceAll(string(valid), "\n", "\r\n")), ErrInvalidMessage},
		{"missing final newline", []byte(strings.TrimRight(string(valid), "\n")), ErrInvalidMessage},
		{"invalid UTF-8", append([]byte{0xff}, valid...), ErrInvalidMessage},
		{"duplicate key", []byte(strings.Replace(string(valid), `"type": "request",`, `"type": "request", "type": "request",`, 1)), ErrInvalidMessage},
		{"trailing content", append(valid, []byte("{}\n")...), ErrInvalidMessage},
		{"too large", append(valid[:len(valid)-2], []byte(`,"x-pad":"`+strings.Repeat("a", MaxMessageBytes)+`"}`+"\n")...), ErrTooLarge},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := ValidateMessage(testCase.data)
			if got := codeOf(err); got != testCase.code {
				t.Errorf("got %v, want code %s", err, testCase.code)
			}
		})
	}
}

func TestValidateMessageUnsupportedVersion(t *testing.T) {
	err := ValidateMessage(readVector(t, "invalid/unsupported-version.json"))
	if got := codeOf(err); got != ErrUnsupportedVersion {
		t.Errorf("got %v, want code %s", err, ErrUnsupportedVersion)
	}
}

func TestValidateMessageReportsLocation(t *testing.T) {
	err := ValidateMessage(readVector(t, "invalid/uppercase-member.json"))
	if err == nil || !strings.Contains(err.Error(), "/to/0") {
		t.Errorf("error should point at /to/0, got %v", err)
	}
}

func TestCheckBatch(t *testing.T) {
	message := readVector(t, "valid/request.json")
	batch := func(count, size int) [][]byte {
		messages := make([][]byte, count)
		for index := range messages {
			messages[index] = make([]byte, size)
		}
		return messages
	}
	cases := []struct {
		name     string
		messages [][]byte
		code     Code
	}{
		{"single message", [][]byte{message}, ""},
		{"empty batch", nil, ErrInvalidMessage},
		{"at message limit", batch(MaxBatchMessages, 1), ""},
		{"too many messages", batch(MaxBatchMessages+1, 1), ErrTooLarge},
		{"at byte limit", batch(16, MaxBatchBytes/16), ""},
		{"too many bytes", batch(17, MaxBatchBytes/16), ErrTooLarge},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := CheckBatch(testCase.messages)
			if got := codeOf(err); got != testCase.code {
				t.Errorf("got %v, want code %q", err, testCase.code)
			}
		})
	}
}
