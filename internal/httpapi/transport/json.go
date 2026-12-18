package transport

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

type Nullable[T any] struct {
	value     *T
	specified bool
}

func NewNullableWithValue[T any](value T) Nullable[T] {
	return Nullable[T]{value: &value, specified: true}
}
func NewNullNullable[T any]() Nullable[T] { return Nullable[T]{specified: true} }
func (n Nullable[T]) IsZero() bool        { return !n.specified }
func (n Nullable[T]) IsNull() bool        { return n.specified && n.value == nil }
func (n Nullable[T]) MarshalJSONTo(encoder *jsontext.Encoder) error {
	return json.MarshalEncode(encoder, n.value)
}
func (n *Nullable[T]) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	var value *T
	if err := json.UnmarshalDecode(decoder, &value); err != nil {
		return err
	}
	*n = Nullable[T]{value: value, specified: true}
	return nil
}
