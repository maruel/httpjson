// Copyright 2025 Marc-Antoine Ruel. All rights reserved.
// Use of this source code is governed under the Apache License, Version 2.0
// that can be found in the LICENSE file.

// JSON REST client: Get/Post, response decoding, unknown-field detection, lenient decoding

// Package httpjson is a deceptively simple JSON REST HTTP client.
package httpjson

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
)

// DefaultClient uses [http.DefaultClient] and refuses unknown fields, returning [*UnknownFieldError] on them.
var DefaultClient = Client{}

// Client is a JSON REST HTTP client using good default behavior.
type Client struct {
	// Client defaults to [http.DefaultClient]. Override with [http.RoundTripper] to
	// add functionality. See github.com/maruel/roundtrippers for useful ones
	// like logging, compression and more!
	Client *http.Client
	// Lenient allows unknown fields in the response.
	//
	// This inhibits from calling DisallowUnknownFields() on the JSON decoder, which will generally return a
	// [*UnknownFieldError].
	//
	// Use this in production so that your client doesn't break when the server
	// add new fields.
	Lenient bool

	_ struct{}
}

// Get simplifies doing an HTTP GET in JSON. Returns [*Error] on failure.
//
// It fails on unknown fields in the response, returning [*UnknownFieldError] on them.
//
// Buffers response body in memory.
func (c *Client) Get(ctx context.Context, url string, hdr http.Header, out any) error {
	resp, err := c.GetRequest(ctx, url, hdr)
	if err != nil {
		return err
	}
	return c.decodeResponse(resp, out)
}

// GetRequest simplifies doing an HTTP GET in JSON. Returns [*Error] on failure.
//
// It is a shorthand for Request().
//
// It initiates the requests and returns the response back for further processing.
func (c *Client) GetRequest(ctx context.Context, url string, hdr http.Header) (*http.Response, error) {
	return c.Request(ctx, "GET", url, hdr, nil)
}

// Post simplifies doing an HTTP POST in JSON. Returns [*Error] on failure.
//
// It fails on unknown fields in the response, returning [*UnknownFieldError] on them.
//
// Buffers both post data and response body in memory.
func (c *Client) Post(ctx context.Context, url string, hdr http.Header, in, out any) error {
	resp, err := c.PostRequest(ctx, url, hdr, in)
	if err != nil {
		return err
	}
	return c.decodeResponse(resp, out)
}

// PostRequest simplifies doing an HTTP POST in JSON. Returns [*Error] on failure.
//
// It initiates the requests and returns the response back for further processing.
// Buffers post data in memory.
func (c *Client) PostRequest(ctx context.Context, url string, hdr http.Header, in any) (*http.Response, error) {
	if in == nil {
		// Catch inattentionnal nil.
		return nil, errors.New("in is nil")
	}
	return c.Request(ctx, "POST", url, hdr, in)
}

// Request simplifies doing an HTTP PATCH/DELETE/PUT in JSON.
//
// In is optional.
//
// It initiates the requests and returns the response back for further processing.
// Buffers post data in memory.
func (c *Client) Request(ctx context.Context, method, url string, hdr http.Header, in any) (*http.Response, error) {
	var b io.Reader
	if in != nil {
		buf := &bytes.Buffer{}
		e := json.NewEncoder(buf)
		// OMG this took me a while to figure this out. This affects LLM token encoding.
		e.SetEscapeHTML(false)
		if err := e.Encode(in); err != nil {
			return nil, fmt.Errorf("internal error: %w", err)
		}
		b = buf
	}
	req, err := http.NewRequestWithContext(ctx, method, url, b)
	if err != nil {
		return nil, err
	}
	return c.Do(req, hdr)
}

// Do sets the correct headers and allow adding per-request headers.
func (c *Client) Do(req *http.Request, hdr http.Header) (*http.Response, error) {
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	for k, v := range hdr {
		switch len(v) {
		case 0:
			req.Header.Del(k)
		case 1:
			req.Header.Set(k, v[0])
		default:
			for _, vv := range v {
				req.Header.Add(k, vv)
			}
		}
	}
	client := c.Client
	if client == nil {
		client = http.DefaultClient
	}
	return client.Do(req)
}

func (c *Client) decodeResponse(resp *http.Response, out any) error {
	b, err := io.ReadAll(resp.Body)
	if err2 := resp.Body.Close(); err == nil {
		err = err2
	}
	if err != nil {
		return fmt.Errorf("failed to read server response: %w", err)
	}
	if err = decodeJSON(b, out, c.Lenient); err != nil {
		return errors.Join(err, &Error{ResponseBody: b, StatusCode: resp.StatusCode, Status: resp.Status, Header: resp.Header, PrintBody: true})
	}
	return nil
}

// DecodeResponse parses the response body as JSON, trying strict decoding for
// each of the output struct passed in, falling back as the decoding fails. It
// then closes the response body.
//
// Returns the index of which output structured was decoded along joined errors
// for both json decode failure ([*json.UnmarshalTypeError], [*json.SyntaxError],
// [*json.InvalidUnmarshalError]) and HTTP status code ([*Error]). Returns
// -1 as the index if no output was decoded.
//
// Buffers response body in memory.
func DecodeResponse(resp *http.Response, out ...any) (int, error) {
	res := -1
	b, err := io.ReadAll(resp.Body)
	if err2 := resp.Body.Close(); err == nil {
		err = err2
	}
	if err != nil {
		return res, fmt.Errorf("failed to read server response: %w", err)
	}
	var errs []error
	for i := range out {
		if err = decodeJSON(b, out[i], false); err == nil {
			res = i
			break
		}
		errs = append(errs, fmt.Errorf("failed to decode server response option #%d: %w", i, err))
	}
	if len(errs) != 0 || resp.StatusCode >= 400 {
		// Include the body in case of error so the user can diagnose.
		errs = append(errs, &Error{ResponseBody: b, StatusCode: resp.StatusCode, Status: resp.Status, Header: resp.Header, PrintBody: len(errs) != 0})
	}
	return res, errors.Join(errs...)
}

// FindExtraKeys returns all unknown fields in value as [*UnknownFieldError]. It runs recursively.
//
// For best result, value should be either map[string]any or []any.
func FindExtraKeys(t reflect.Type, value any) []error {
	return findExtraKeysGeneric(t, t, value, "")
}

func decodeJSON(b []byte, out any, lenient bool) error {
	d := json.NewDecoder(bytes.NewReader(b))
	if !lenient {
		d.DisallowUnknownFields()
	}
	d.UseNumber()
	if err := d.Decode(out); err != nil {
		if lenient {
			return err
		}
		// decode.object() in encoding/json.go does not return a structured error
		// when an unknown field is found. Process it manually or when the type is wrong.
		if s := err.Error(); strings.Contains(s, "json: unknown field ") || strings.Contains(s, "json: cannot unmarshal ") {
			// Decode again but this time capture all errors.
			m := map[string]any{}
			d = json.NewDecoder(bytes.NewReader(b))
			d.UseNumber()
			if d.Decode(&m) == nil {
				if err2 := errors.Join(FindExtraKeys(reflect.TypeOf(out), m)...); err2 != nil {
					return err2
				}
			}
			return err
		}
		return err
	}
	return nil
}

func findExtraKeysGeneric(root, t reflect.Type, value any, prefix string) []error {
	if value == nil {
		return nil
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	for {
		if v := reflect.ValueOf(value); v.Kind() == reflect.Pointer {
			value = v.Elem().Interface()
		} else {
			break
		}
	}
	switch t.Kind() {
	case reflect.Struct:
		if v, ok := value.(map[string]any); ok {
			return findExtraKeysStruct(root, t, v, prefix)
		}
		return []error{&UnknownFieldError{
			StructType: root.String(),
			Field:      prefix,
			FieldType:  fmt.Sprintf("%T", value),
			FieldValue: value,
		}}
	case reflect.Map:
		return findExtraKeysMap(root, t, value, prefix)
	case reflect.Slice, reflect.Array:
		return findExtraKeysSlice(root, t, value, prefix)
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Uintptr, reflect.Float32, reflect.Float64,
		reflect.Complex64, reflect.Complex128,
		reflect.String,
		reflect.Interface:
		// TODO: Confirm the type. Interface fields hold any JSON value, the declared type opted out of strict
		// checking.
		return nil
	// case reflect.Chan, reflect.Func, reflect.UnsafePointer:
	default:
		return []error{&UnknownFieldError{
			StructType: root.String(),
			Field:      prefix,
			FieldType:  fmt.Sprintf("%T", value),
			FieldValue: value,
		}}
	}
}

func findExtraKeysStruct(root, t reflect.Type, data map[string]any, prefix string) []error {
	validFields := collectJSONFields(t)
	var out []error
	for key, value := range data {
		v := key
		if prefix != "" {
			v = prefix + "." + key
		}
		if name, ok := validFields[key]; !ok {
			out = append(out, &UnknownFieldError{
				StructType: root.String(),
				Field:      v,
				FieldType:  fmt.Sprintf("%T", value),
				FieldValue: value,
			})
		} else if st, ok := t.FieldByName(name); ok {
			out = append(out, findExtraKeysGeneric(root, st.Type, value, v)...)
		}
	}
	return out
}

// collectJSONFields returns a map from JSON field name to Go field name for a struct type,
// recursing into anonymous (embedded) fields. Fields with json:"-" tags are skipped.
func collectJSONFields(t reflect.Type) map[string]string {
	fields := make(map[string]string, t.NumField())
	collectJSONFieldsRecursive(t, fields)
	return fields
}

func collectJSONFieldsRecursive(t reflect.Type, fields map[string]string) {
	for f := range t.Fields() {
		if f.PkgPath != "" {
			continue // unexported
		}
		if f.Anonymous {
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			collectJSONFieldsRecursive(ft, fields)
			continue
		}
		jsonName, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if jsonName == "" {
			jsonName = f.Name
		} else if jsonName == "-" {
			continue
		}
		// First declaration wins (direct fields shadow embedded ones).
		if _, exists := fields[jsonName]; !exists {
			fields[jsonName] = f.Name
		}
	}
}

func findExtraKeysMap(root, t reflect.Type, data any, prefix string) []error {
	d2 := reflect.ValueOf(data)
	if d2.Kind() != reflect.Map {
		return []error{&UnknownFieldError{
			StructType: root.String(),
			Field:      prefix,
			FieldType:  fmt.Sprintf("%T", data),
			FieldValue: data,
		}}
	}
	var out []error
	vt := t.Elem()
	for _, key := range d2.MapKeys() {
		if key.Kind() != reflect.String {
			// A map key is not a dict. This is a general decoding error, the JSON data is invalid. This cannot
			// happen.
			out = append(out, fmt.Errorf("invalid json: %s[%q] is not a valid JSON key; type %s, must be string", prefix, key.String(), key.Type()))
		}
		v := d2.MapIndex(key)
		out = append(out, findExtraKeysGeneric(root, vt, v.Interface(), prefix+fmt.Sprintf("[%s]", key))...)
	}
	return out
}

func findExtraKeysSlice(root, t reflect.Type, data any, prefix string) []error {
	d2 := reflect.ValueOf(data)
	if d2.Kind() != reflect.Slice && d2.Kind() != reflect.Array {
		// []byte fields are decoded by json.Unmarshal into map[string]any as
		// a string (base64), not as a slice. Accept a string when the target
		// is []byte or [N]byte.
		if isByteSliceOrArray(t) {
			// json.RawMessage holds raw JSON of any kind.
			if t == reflect.TypeFor[json.RawMessage]() || d2.Kind() == reflect.String {
				return nil
			}
		}
		return []error{
			&UnknownFieldError{
				StructType: root.String(),
				Field:      prefix,
				FieldType:  fmt.Sprintf("%T", data),
				FieldValue: data,
			},
		}
	}
	var out []error
	for i := range d2.Len() {
		out = append(out, findExtraKeysGeneric(root, t.Elem(), d2.Index(i).Interface(), prefix+fmt.Sprintf("[%d]", i))...)
	}
	return out
}

// isByteSliceOrArray reports whether t is []byte or [N]byte.
func isByteSliceOrArray(t reflect.Type) bool {
	return (t.Kind() == reflect.Slice || t.Kind() == reflect.Array) && t.Elem().Kind() == reflect.Uint8
}

//

// Error represents an HTTP request that returned an HTTP error.
// It contains the response body if any.
type Error struct {
	ResponseBody []byte
	StatusCode   int
	Status       string
	// Header is the response headers, such as Retry-After.
	Header    http.Header
	PrintBody bool
}

// Error implements error, returning "http <status code>".
func (h *Error) Error() string {
	out := fmt.Sprintf("http %d", h.StatusCode)
	if h.PrintBody {
		out += "\n" + string(h.ResponseBody)
	}
	return out
}

// UnknownFieldError is one unknown field in the JSON response.
type UnknownFieldError struct {
	StructType string
	Field      string
	FieldType  string
	FieldValue any
}

// Error implements the error interface.
func (e *UnknownFieldError) Error() string {
	if e.FieldValue == nil {
		return fmt.Sprintf("unknown field %s.%s of type %s with value %v", e.StructType, e.Field, e.FieldType, e.FieldValue)
	}
	return fmt.Sprintf("unknown field %s.%s of type %s with value %q", e.StructType, e.Field, e.FieldType, e.FieldValue)
}
