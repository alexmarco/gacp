package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/alexmarco/gacp/spec"
)

// Version is the protocol version implemented by this package.
const Version = "0.1"

// Size limits from spec section 5.6.
const (
	MaxMessageBytes  = 65536
	MaxBatchMessages = 100
	MaxBatchBytes    = 1 << 20
)

const (
	messageSchemaURL  = "https://gacp.invalid/spec/message.schema.json"
	registrySchemaURL = "https://gacp.invalid/spec/registry.schema.json"
	// The registry schema is a oneOf of these two definitions, told apart by
	// "kind". Validating against the matching one gives clearer errors.
	memberSchemaURL      = registrySchemaURL + "#/$defs/member"
	joinRequestSchemaURL = registrySchemaURL + "#/$defs/joinRequest"
)

var schemas = sync.OnceValues(func() (map[string]*jsonschema.Schema, error) {
	compiler := jsonschema.NewCompiler()
	sources := map[string][]byte{
		messageSchemaURL:  spec.MessageSchema,
		registrySchemaURL: spec.RegistrySchema,
	}
	for url, source := range sources {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(source))
		if err != nil {
			return nil, fmt.Errorf("embedded schema %s: %w", url, err)
		}
		if err := compiler.AddResource(url, doc); err != nil {
			return nil, fmt.Errorf("embedded schema %s: %w", url, err)
		}
	}
	locations := []string{messageSchemaURL, registrySchemaURL, memberSchemaURL, joinRequestSchemaURL}
	compiled := make(map[string]*jsonschema.Schema, len(locations))
	for _, location := range locations {
		schema, err := compiler.Compile(location)
		if err != nil {
			return nil, fmt.Errorf("embedded schema %s: %w", location, err)
		}
		compiled[location] = schema
	}
	return compiled, nil
})

// ValidateMessage checks a serialized message against spec sections 5.1, 5.6
// and message.schema.json.
func ValidateMessage(data []byte) error {
	if len(data) > MaxMessageBytes {
		return Errorf(ErrTooLarge, "message is %d bytes; the limit is %d", len(data), MaxMessageBytes)
	}
	if err := checkSerialization(data); err != nil {
		return err
	}
	instance, err := decode(data)
	if err != nil {
		return err
	}
	if object, ok := instance.(map[string]any); ok {
		if version, ok := object["version"].(string); ok && version != Version {
			return Errorf(ErrUnsupportedVersion, "message version %q is not supported; this client implements %s", version, Version)
		}
	}
	return validateAgainst(messageSchemaURL, instance)
}

// ValidateRegistryDocument checks a registry entry or a join request against
// registry.schema.json.
func ValidateRegistryDocument(data []byte) error {
	instance, err := decode(data)
	if err != nil {
		return err
	}
	location := registrySchemaURL
	if object, ok := instance.(map[string]any); ok {
		switch object["kind"] {
		case "member":
			location = memberSchemaURL
		case "join-request":
			location = joinRequestSchemaURL
		}
	}
	return validateAgainst(location, instance)
}

// CheckBatch enforces the batch limits of spec section 5.6.
func CheckBatch(messages [][]byte) error {
	if len(messages) == 0 {
		return Errorf(ErrInvalidMessage, "a batch needs at least one message")
	}
	if len(messages) > MaxBatchMessages {
		return Errorf(ErrTooLarge, "batch has %d messages; the limit is %d", len(messages), MaxBatchMessages)
	}
	total := 0
	for _, message := range messages {
		total += len(message)
	}
	if total > MaxBatchBytes {
		return Errorf(ErrTooLarge, "batch is %d bytes; the limit is %d", total, MaxBatchBytes)
	}
	return nil
}

// checkSerialization applies the byte-level rules of spec section 5.1.
func checkSerialization(data []byte) error {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		return Errorf(ErrInvalidMessage, "message starts with a UTF-8 byte order mark")
	case !utf8.Valid(data):
		return Errorf(ErrInvalidMessage, "message is not valid UTF-8")
	case bytes.IndexByte(data, '\r') >= 0:
		return Errorf(ErrInvalidMessage, "message contains carriage returns; use \\n line endings")
	case !bytes.HasSuffix(data, []byte("\n")):
		return Errorf(ErrInvalidMessage, "message does not end with a newline")
	}
	return nil
}

// decode parses a single JSON document, rejecting duplicate object keys and
// trailing content, and returns it in the form the schema validator expects.
func decode(data []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := checkValue(decoder, ""); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, Errorf(ErrInvalidMessage, "unexpected content after the JSON document")
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, Errorf(ErrInvalidMessage, "invalid JSON: %v", err)
	}
	return instance, nil
}

func checkValue(decoder *json.Decoder, path string) error {
	token, err := decoder.Token()
	if err != nil {
		return Errorf(ErrInvalidMessage, "invalid JSON: %v", err)
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delimiter {
	case '{':
		seen := map[string]bool{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return Errorf(ErrInvalidMessage, "invalid JSON: %v", err)
			}
			key := keyToken.(string)
			if seen[key] {
				return Errorf(ErrInvalidMessage, "duplicate key %q in %s", key, pointer(path))
			}
			seen[key] = true
			if err := checkValue(decoder, path+"/"+key); err != nil {
				return err
			}
		}
	case '[':
		for index := 0; decoder.More(); index++ {
			if err := checkValue(decoder, fmt.Sprintf("%s/%d", path, index)); err != nil {
				return err
			}
		}
	}
	if _, err := decoder.Token(); err != nil {
		return Errorf(ErrInvalidMessage, "invalid JSON: %v", err)
	}
	return nil
}

func validateAgainst(url string, instance any) error {
	compiled, err := schemas()
	if err != nil {
		return err
	}
	if err := compiled[url].Validate(instance); err != nil {
		var validationError *jsonschema.ValidationError
		if errors.As(err, &validationError) {
			return Errorf(ErrInvalidMessage, "does not match the schema: %s", summarize(validationError))
		}
		return Errorf(ErrInvalidMessage, "does not match the schema: %v", err)
	}
	return nil
}

// summarize flattens the validator's text output, one "- at ..." line per
// cause, into a single line.
func summarize(validationError *jsonschema.ValidationError) string {
	lines := strings.Split(validationError.Error(), "\n")
	var entries []string
	for _, line := range lines[1:] {
		if entry := strings.TrimPrefix(strings.TrimSpace(line), "- "); entry != "" {
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		return lines[0]
	}
	return strings.Join(entries, "; ")
}

func pointer(path string) string {
	if path == "" {
		return "the document root"
	}
	return path
}
