package entity

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
)

// Fields SetField can change, one at a time.
const (
	FieldRole      = "role"
	FieldSummary   = "summary"
	FieldAttribute = "attribute"
)

// ErrFieldChanged: the field no longer holds what the change was made from.
var ErrFieldChanged = errors.New("the field has changed since")

// FieldValue is what one field of an element holds. Key names the attribute
// when Field is FieldAttribute. Exists is false only for an attribute the
// element does not have.
type FieldValue struct {
	Field  string `json:"field"`
	Key    string `json:"key,omitempty"`
	Value  string `json:"value"`
	Exists bool   `json:"exists"`
}

// FieldOf reads one field of e.
func FieldOf(e Entity, field, key string) (FieldValue, error) {
	v := FieldValue{Field: field, Exists: true}
	switch field {
	case FieldRole:
		v.Value = e.Role
	case FieldSummary:
		v.Value = e.Summary
	case FieldAttribute:
		if key == "" {
			return FieldValue{}, errors.New("an attribute needs its key")
		}
		v.Key = key
		v.Value, v.Exists = e.Attributes[key]
	default:
		return FieldValue{}, fmt.Errorf("unknown field %q; use role, summary or attribute", field)
	}
	return v, nil
}

// SetField moves one field of an element from one value to another, and
// nothing else: when it no longer holds from, it is left alone and
// ErrFieldChanged returned. A to that does not exist takes the attribute off.
func (r *Repo) SetField(ctx context.Context, now int64, projectID, id string, from, to FieldValue) error {
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	e, err := scan(tx.QueryRowContext(ctx, baseSelect+` WHERE id = ? AND project_id = ?`, id, projectID))
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	cur, err := FieldOf(e, from.Field, from.Key)
	if err != nil {
		return err
	}
	if cur != from {
		return ErrFieldChanged
	}
	column, value := from.Field, to.Value
	if from.Field == FieldAttribute {
		attrs := maps.Clone(e.Attributes)
		if attrs == nil {
			attrs = map[string]string{}
		}
		if to.Exists {
			attrs[from.Key] = to.Value
		} else {
			delete(attrs, from.Key)
		}
		b, err := json.Marshal(attrs)
		if err != nil {
			return err
		}
		column, value = "attributes", string(b)
	}
	// column is one of three literals: FieldOf refused every other field.
	if _, err := tx.ExecContext(ctx, `UPDATE entities SET `+column+` = ?, updated_at = ? WHERE id = ?`, value, now, id); err != nil {
		return err
	}
	return tx.Commit()
}
