// Copyright 2025 Marc-Antoine Ruel. All rights reserved.
// Use of this source code is governed under the Apache License, Version 2.0
// that can be found in the LICENSE file.

// Test HTTP JSON request encoding and response handling.

package httpjson

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
)

func TestClient(t *testing.T) {
	t.Parallel()
	// serve answers each request with body, after handler checks it.
	serve := func(t *testing.T, body string, handler func(r *http.Request)) string {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if handler != nil {
				handler(r)
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if _, err := w.Write([]byte(body)); err != nil {
				t.Error(err)
			}
		}))
		t.Cleanup(ts.Close)
		return ts.URL
	}
	t.Run("Get", func(t *testing.T) {
		t.Parallel()
		t.Run("valid", func(t *testing.T) {
			t.Parallel()
			var out struct {
				Output string `json:"output"`
			}
			if err := (&Client{}).Get(t.Context(), serve(t, `{"output":"data"}`, nil), nil, &out); err != nil {
				t.Fatal(err)
			}
			if out.Output != "data" {
				t.Errorf("Output = %q, want data", out.Output)
			}
		})
		t.Run("header", func(t *testing.T) {
			t.Parallel()
			for name, values := range map[string][]string{"add": {"value"}, "multiple": {"value1", "value2"}} {
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					url := serve(t, "null", func(r *http.Request) {
						if got := r.Header.Values("X-Test"); !slices.Equal(got, values) {
							t.Errorf("X-Test = %q, want %q", got, values)
						}
					})
					if err := (&Client{}).Get(t.Context(), url, http.Header{"X-Test": values}, &map[string]string{}); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
		t.Run("error", func(t *testing.T) {
			t.Parallel()
			t.Run("url", func(t *testing.T) {
				t.Parallel()
				if err := (&Client{}).Get(t.Context(), "bad\x00url", nil, nil); err == nil {
					t.Fatal("expected error")
				}
			})
			t.Run("bad decode", func(t *testing.T) {
				t.Parallel()
				var out struct {
					Output string `json:"output"`
				}
				err := (&Client{}).Get(t.Context(), serve(t, "not json", nil), nil, &out)
				if _, ok := errors.AsType[*Error](err); !ok {
					t.Error("expected Error")
				}
				if _, ok := errors.AsType[*json.SyntaxError](err); !ok {
					t.Error("expected json.SyntaxError")
				}
				want := "invalid character 'o' in literal null (expecting 'u')\nhttp 200\nnot json"
				if err == nil || err.Error() != want {
					t.Errorf("error = %q, want %q", err, want)
				}
			})
			t.Run("unexpected field", func(t *testing.T) {
				t.Parallel()
				url := serve(t, `{"output":"data"}`, nil)
				var out struct {
					Different string `json:"different"`
				}
				c := Client{}
				err := c.Get(t.Context(), url, nil, &out)
				if _, ok := errors.AsType[*json.SyntaxError](err); ok {
					t.Error("unexpected json.SyntaxError")
				}
				want := "unknown field *struct { Different string \"json:\\\"different\\\"\" }.output of type string with value \"data\"\nhttp 200\n{\"output\":\"data\"}"
				if err == nil || err.Error() != want {
					t.Errorf("error = %q, want %q", err, want)
				}
				c.Lenient = true
				if err := c.Get(t.Context(), url, nil, &out); err != nil {
					t.Errorf("lenient: %v", err)
				}
			})
		})
	})
	t.Run("Post", func(t *testing.T) {
		t.Parallel()
		t.Run("valid", func(t *testing.T) {
			t.Parallel()
			url := serve(t, `{"output":"data"}`, func(r *http.Request) {
				var in struct {
					Input string `json:"input"`
				}
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
					t.Error(err)
				}
				if in.Input != "data" {
					t.Errorf("Input = %q, want data", in.Input)
				}
			})
			var out struct {
				Output string `json:"output"`
			}
			if err := (&Client{}).Post(t.Context(), url, nil, map[string]string{"input": "data"}, &out); err != nil {
				t.Fatal(err)
			}
			if out.Output != "data" {
				t.Errorf("Output = %q, want data", out.Output)
			}
		})
		t.Run("error url", func(t *testing.T) {
			t.Parallel()
			if err := (&Client{}).Post(t.Context(), "bad\x00url", nil, nil, nil); err == nil {
				t.Fatal("expected error")
			}
		})
	})
}

func TestError_header(t *testing.T) {
	t.Parallel()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
		if _, err := w.Write([]byte("slow down")); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(ts.Close)
	check := func(t *testing.T, err error) {
		herr, ok := errors.AsType[*Error](err)
		if !ok {
			t.Fatalf("got %v, want *Error", err)
		}
		if got := herr.Header.Get("Retry-After"); got != "30" {
			t.Errorf("Retry-After = %q, want 30", got)
		}
	}
	t.Run("Get", func(t *testing.T) {
		t.Parallel()
		var out map[string]any
		check(t, DefaultClient.Get(t.Context(), ts.URL, nil, &out))
	})
	t.Run("DecodeResponse", func(t *testing.T) {
		t.Parallel()
		resp, err := DefaultClient.GetRequest(t.Context(), ts.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		_, err = DecodeResponse(resp, &out)
		check(t, err)
	})
}

func TestDecodeJSON(t *testing.T) {
	t.Parallel()
	var out struct {
		Output string `json:"output"`
		Extra  string `json:"extra"`
	}
	data := []string{
		`{"output":"data"}`,
		`{"output":"data", "extra":"value"}`,
	}
	for i := range data {
		if err := decodeJSON([]byte(data[i]), &out, false); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDecodeJSON_error(t *testing.T) {
	t.Parallel()
	type NamedNested struct {
		FieldA string
		FieldB int
	}
	type Example struct {
		Name         string `foo:"very bar" json:"name"`
		Age          int    `json:"age,omitempty"`
		Numbers      []int  `json:"numbers,omitzero"`
		Ignored      string `json:"-"`
		Nested       NamedNested
		UnnamedArray []struct {
			FieldC string
		} `json:"unnamed_array"`
	}
	example := reflect.TypeFor[Example]()
	t.Run("root", func(t *testing.T) {
		t.Parallel()
		data := map[string]any{
			"name":    "John",
			"age":     30,
			"numbers": []int{1, 2, 3},
			"Ignored": "unexpected",
		}
		want := []error{&UnknownFieldError{StructType: "httpjson.Example", Field: "Ignored", FieldType: "string", FieldValue: "unexpected"}}
		if got := findExtraKeysGeneric(example, example, data, ""); !errorsEqual(got, want) {
			t.Errorf("Unexpected\nwant: %v\ngot:  %v", want, got)
		}
	})
	t.Run("nested", func(t *testing.T) {
		t.Parallel()
		data := map[string]any{
			"Nested": map[string]any{
				"FieldA": "value",
				"FieldB": 42,
				"Extra2": "unexpected_nested",
			},
		}
		got := findExtraKeysGeneric(example, example, data, "")
		want := []error{&UnknownFieldError{StructType: "httpjson.Example", Field: "Nested.Extra2", FieldType: "string", FieldValue: "unexpected_nested"}}
		if !errorsEqual(got, want) {
			t.Errorf("Unexpected\nwant: %v\ngot:  %v", want, got)
		}
	})
	t.Run("unnamed", func(t *testing.T) {
		t.Parallel()
		data := map[string]any{
			"unnamed_array": []map[string]any{
				{
					"FieldC": "value",
					"Extra3": "unexpected_unnamed",
				},
			},
		}
		got := FindExtraKeys(example, data)
		want := []error{&UnknownFieldError{StructType: "httpjson.Example", Field: "unnamed_array[0].Extra3", FieldType: "string", FieldValue: "unexpected_unnamed"}}
		if !errorsEqual(got, want) {
			t.Errorf("Unexpected\nwant: %v\ngot:  %v", want, got)
		}
	})
}

func TestFindExtraKeys(t *testing.T) {
	t.Parallel()
	type Base struct {
		Name  string `json:"Name"`
		Value int    `json:"Value"`
	}
	type EmbeddedStruct struct {
		Base

		Extra int `json:"-"`
	}
	type ShadowingStruct struct {
		Base

		Name string `json:"Name"` // shadows Base.Name
	}
	type Labeled struct {
		Label string `json:"Label"`
	}
	type MultiEmbedded struct {
		Base
		Labeled
	}
	type Middle struct {
		Labeled

		Count int `json:"Count"`
	}
	type DeepEmbedded struct {
		Base
		Middle
	}
	type PtrEmbedded struct {
		*Base

		Own string `json:"Own"`
	}
	type SubType struct {
		A int `json:"A"`
		B int `json:"B"`
	}
	type ExtraInPromoted struct {
		Base

		Sub SubType `json:"Sub"`
	}
	type NestedStruct struct {
		ValidField string
	}
	type TestStruct struct {
		Field1 string
		Field2 int
		Nested NestedStruct
	}
	type ByteContainer struct {
		Data []byte
	}
	type FixedByteContainer struct {
		Data [4]byte
	}
	type NestedByteContainer struct {
		Inner ByteContainer
	}
	tests := []struct {
		name   string
		t      reflect.Type
		data   any
		prefix string
		want   []error
	}{
		{
			name: "Valid nil",
			t:    reflect.TypeFor[[]NestedStruct](),
			data: nil,
		},
		{
			name: "Valid slice with no extra keys",
			t:    reflect.TypeFor[[]NestedStruct](),
			data: []map[string]any{{"ValidField": "value1"}, {"ValidField": "value2"}},
		},
		{
			name: "Valid slice with no extra keys (ptr)",
			t:    reflect.TypeFor[[]*NestedStruct](),
			data: []map[string]any{{"ValidField": "value1"}, {"ValidField": "value2"}},
		},
		{
			name: "Slice with extra keys",
			t:    reflect.TypeFor[[]NestedStruct](),
			data: []map[string]any{{"ValidField": "value1", "ExtraField": "extra"}},
			// Technically the '.' is incorrect. It comes from reflect.Type.String().
			want: []error{&UnknownFieldError{StructType: "[]httpjson.NestedStruct.[0]", Field: "ExtraField", FieldType: "string", FieldValue: "extra"}},
		},
		{
			name: "Empty slice",
			t:    reflect.TypeFor[[]NestedStruct](),
			data: []map[string]any{},
		},
		{
			name: "Non-slice data",
			t:    reflect.TypeFor[[]NestedStruct](),
			data: "invalid",
			want: []error{&UnknownFieldError{StructType: "[]httpjson.NestedStruct", Field: "", FieldType: "string", FieldValue: "invalid"}},
		},
		{
			name: "Byte slice with string data (base64)",
			t:    reflect.TypeFor[ByteContainer](),
			data: map[string]any{"Data": "aGVsbG8="},
		},
		{
			name: "RawMessage with object data",
			t:    reflect.TypeOf(struct{ Data json.RawMessage }{}),
			data: map[string]any{"Data": map[string]any{"k": 1}},
		},
		{
			name: "RawMessage with array data",
			t:    reflect.TypeOf(struct{ Data json.RawMessage }{}),
			data: map[string]any{"Data": []any{1, 2}},
		},
		{
			name: "RawMessage with string data",
			t:    reflect.TypeOf(struct{ Data json.RawMessage }{}),
			data: map[string]any{"Data": "raw"},
		},
		{
			name: "Map with nested object data",
			t:    reflect.TypeOf(struct{ Data map[string]any }{}),
			data: map[string]any{"Data": map[string]any{"k": map[string]any{"n": 1}}},
		},
		{
			name: "Byte array with string data (base64)",
			t:    reflect.TypeFor[FixedByteContainer](),
			data: map[string]any{"Data": "aGVsbG8="},
		},
		{
			name: "Byte slice with non-string data",
			t:    reflect.TypeFor[ByteContainer](),
			data: map[string]any{"Data": 42},
			want: []error{&UnknownFieldError{StructType: "httpjson.ByteContainer", Field: "Data", FieldType: "int", FieldValue: 42}},
		},
		{
			name: "Nested byte slice as string",
			t:    reflect.TypeFor[NestedByteContainer](),
			data: map[string]any{"Inner": map[string]any{"Data": "aGVsbG8="}},
		},
		{
			name: "Valid map with no extra keys",
			t:    reflect.TypeFor[TestStruct](),
			data: map[string]any{"Field1": "value1", "Field2": 42, "Nested": map[string]any{"ValidField": "nestedValue"}},
		},
		{
			name: "Inconsistent map",
			t:    reflect.TypeFor[map[string]string](),
			data: map[string]any{"str": "foo", "int": 42},
		},
		{
			name: "Inconsistent map",
			t:    reflect.TypeFor[map[string]string](),
			data: []any{"str", 42},
			want: []error{&UnknownFieldError{StructType: "map[string]string", Field: "", FieldType: "[]interface {}", FieldValue: []any{"str", 42}}},
		},
		{
			name: "Map with extra keys at top level",
			t:    reflect.TypeFor[TestStruct](),
			data: map[string]any{"Field1": "value1", "ExtraField": "extra"},
			want: []error{&UnknownFieldError{StructType: "httpjson.TestStruct", Field: "ExtraField", FieldType: "string", FieldValue: "extra"}},
		},
		{
			name: "Map with extra keys in nested struct",
			t:    reflect.TypeFor[TestStruct](),
			data: map[string]any{"Field1": "value1", "Nested": map[string]any{"ValidField": "nestedValue", "ExtraNestedField": "extra"}},
			want: []error{&UnknownFieldError{StructType: "httpjson.TestStruct", Field: "Nested.ExtraNestedField", FieldType: "string", FieldValue: "extra"}},
		},
		{
			name: "Empty map",
			t:    reflect.TypeFor[TestStruct](),
			data: map[string]any{},
		},
		{
			name: "Map with invalid nested type",
			t:    reflect.TypeFor[TestStruct](),
			data: map[string]any{"Field1": "value1", "Nested": "invalid"},
			want: []error{&UnknownFieldError{StructType: "httpjson.TestStruct", Field: "Nested", FieldType: "string", FieldValue: "invalid"}},
		},
		{
			name: "Embedded struct with promoted fields (no extra)",
			t:    reflect.TypeFor[EmbeddedStruct](),
			data: map[string]any{"Name": "test", "Value": 42},
		},
		{
			name: "Embedded struct with promoted fields (extra)",
			t:    reflect.TypeFor[EmbeddedStruct](),
			data: map[string]any{"Name": "test", "Value": 42, "ExtraField": "bad"},
			want: []error{&UnknownFieldError{StructType: "httpjson.EmbeddedStruct", Field: "ExtraField", FieldType: "string", FieldValue: "bad"}},
		},
		{
			name: "Embedded struct shadowing (direct field wins)",
			t:    reflect.TypeFor[ShadowingStruct](),
			data: map[string]any{"Name": "direct", "Value": 42},
		},
		{
			name: "Multiple embedded structs",
			t:    reflect.TypeFor[MultiEmbedded](),
			data: map[string]any{"Name": "a", "Value": 1, "Label": "x"},
		},
		{
			name: "Multiple embedded structs (extra field)",
			t:    reflect.TypeFor[MultiEmbedded](),
			data: map[string]any{"Name": "a", "Value": 1, "Label": "x", "Bad": true},
			want: []error{&UnknownFieldError{StructType: "httpjson.MultiEmbedded", Field: "Bad", FieldType: "bool", FieldValue: true}},
		},
		{
			name: "Deeply embedded struct",
			t:    reflect.TypeFor[DeepEmbedded](),
			data: map[string]any{"Name": "a", "Value": 1, "Label": "x", "Count": 3},
		},
		{
			name: "Deeply embedded struct (extra in middle)",
			t:    reflect.TypeFor[DeepEmbedded](),
			data: map[string]any{"Name": "a", "Value": 1, "Label": "x", "Count": 3, "Bad": true},
			want: []error{&UnknownFieldError{StructType: "httpjson.DeepEmbedded", Field: "Bad", FieldType: "bool", FieldValue: true}},
		},
		{
			name: "Embedded pointer struct",
			t:    reflect.TypeFor[PtrEmbedded](),
			data: map[string]any{"Name": "a", "Value": 1, "Own": "yes"},
		},
		{
			name: "Embedded pointer struct (extra field)",
			t:    reflect.TypeFor[PtrEmbedded](),
			data: map[string]any{"Name": "a", "Value": 1, "Own": "yes", "Bad": true},
			want: []error{&UnknownFieldError{StructType: "httpjson.PtrEmbedded", Field: "Bad", FieldType: "bool", FieldValue: true}},
		},
		{
			name: "Extra key inside promoted field value",
			t:    reflect.TypeFor[ExtraInPromoted](),
			data: map[string]any{"Name": "a", "Value": 1, "Sub": map[string]any{"A": 1, "B": 2, "C": 3}},
			want: []error{&UnknownFieldError{StructType: "httpjson.ExtraInPromoted", Field: "Sub.C", FieldType: "int", FieldValue: 3}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := FindExtraKeys(tt.t, tt.data); !errorsEqual(got, tt.want) {
				t.Errorf("failed\nwant: %v\ngot:  %v", tt.want, got)
			}
		})
	}
}

func errorsEqual(a, b []error) bool {
	return slices.EqualFunc(a, b, func(x, y error) bool { return x.Error() == y.Error() })
}
