// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package secrets provides process-local, pre-export redaction. It never changes
// caller-owned execution objects. Unknown, unlabelled values are not guaranteed
// to be secrets; producers must label secret fields and register runtime tokens.
package secrets

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const Mask = "****************"

var registry struct {
	sync.RWMutex
	values []string
}

func Add(values ...string) {
	registry.Lock()
	defer registry.Unlock()
	for _, value := range values {
		if value == "" {
			continue
		}
		found := false
		for _, old := range registry.values {
			if old == value {
				found = true
				break
			}
		}
		if !found {
			registry.values = append(registry.values, value)
		}
	}
	sort.SliceStable(registry.values, func(i, j int) bool { return len(registry.values[i]) > len(registry.values[j]) })
}

func Text(value string) string {
	registry.RLock()
	defer registry.RUnlock()
	for _, secret := range registry.values {
		value = strings.ReplaceAll(value, secret, Mask)
	}
	return value
}

// SensitiveName recognizes credential values, not references such as secret
// names, file paths, client IDs or SSH public keys.
func SensitiveName(name string) bool {
	name = strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "").Replace(name))
	switch name {
	case "password", "adminpassword", "clientsecret", "apikey", "accesstoken", "refreshtoken", "bearertoken", "authorization", "privatekey", "token":
		return true
	}
	return strings.HasSuffix(name, "password") || strings.HasSuffix(name, "clientsecret") || strings.HasSuffix(name, "apikey") || strings.HasSuffix(name, "privatekey") || strings.HasSuffix(name, "token")
}

type visit struct {
	typ    reflect.Type
	ptr    uintptr
	length int
}

// Collect includes tagged composite secrets and the credential fields in
// runtime results. Cycles and unexported implementation fields are safe.
func identity(v reflect.Value) visit {
	key := visit{typ: v.Type(), ptr: v.Pointer()}
	if v.Kind() == reflect.Slice {
		key.length = v.Len()
	}
	return key
}

func Collect(value any) {
	seen := map[visit]uint8{}
	var walk func(reflect.Value, bool)
	walk = func(v reflect.Value, sensitive bool) {
		if !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Interface {
			if !v.IsNil() {
				walk(v.Elem(), sensitive)
			}
			return
		}
		if v.Kind() == reflect.Pointer || v.Kind() == reflect.Map || v.Kind() == reflect.Slice {
			if v.IsNil() {
				return
			}
			key := identity(v)
			level := uint8(1)
			if sensitive {
				level = 2
			}
			if seen[key] >= level {
				return
			}
			seen[key] = level
		}
		switch v.Kind() {
		case reflect.Pointer:
			walk(v.Elem(), sensitive)
		case reflect.String:
			if sensitive {
				Add(v.String())
			}
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				f := v.Type().Field(i)
				if f.IsExported() {
					walk(v.Field(i), sensitive || f.Tag.Get("secret") == "true" || SensitiveName(f.Name))
				}
			}
		case reflect.Map:
			iter := v.MapRange()
			for iter.Next() {
				key := iter.Key()
				walk(iter.Value(), sensitive || key.Kind() == reflect.String && SensitiveName(key.String()))
			}
		case reflect.Slice, reflect.Array:
			if sensitive && v.Type().Elem().Kind() == reflect.Uint8 {
				b := make([]byte, v.Len())
				for i := range b {
					b[i] = byte(v.Index(i).Uint())
				}
				Add(string(b), base64.StdEncoding.EncodeToString(b))
				return
			}
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i), sensitive)
			}
		}
	}
	walk(reflect.ValueOf(value), false)
}

func Copy(value any) any {
	Collect(value)
	seen := map[visit]reflect.Value{}
	var copyValue func(reflect.Value) reflect.Value
	copyValue = func(v reflect.Value) reflect.Value {
		if !v.IsValid() {
			return v
		}
		t := v.Type()
		if t == reflect.TypeFor[json.Number]() {
			return v
		}
		if v.Kind() == reflect.Pointer || v.Kind() == reflect.Map || v.Kind() == reflect.Slice {
			if v.IsNil() {
				return reflect.Zero(t)
			}
			if prev, ok := seen[identity(v)]; ok {
				return prev
			}
		}
		switch v.Kind() {
		case reflect.Pointer:
			o := reflect.New(t.Elem())
			seen[identity(v)] = o
			o.Elem().Set(copyValue(v.Elem()))
			return o
		case reflect.Interface:
			o := reflect.New(t).Elem()
			if !v.IsNil() {
				o.Set(copyValue(v.Elem()))
			}
			return o
		case reflect.Struct:
			o := reflect.New(t).Elem()
			o.Set(v)
			for i := 0; i < v.NumField(); i++ {
				f := t.Field(i)
				if !f.IsExported() {
					continue
				}
				if f.Tag.Get("secret") == "true" || SensitiveName(f.Name) {
					if f.Type.Kind() == reflect.String {
						if v.Field(i).String() != "" {
							o.Field(i).SetString(Mask)
						}
					} else {
						o.Field(i).SetZero()
					}
				} else {
					o.Field(i).Set(copyValue(v.Field(i)))
				}
			}
			return o
		case reflect.Map:
			o := reflect.MakeMapWithSize(t, v.Len())
			seen[identity(v)] = o
			iter := v.MapRange()
			for iter.Next() {
				k := iter.Key()
				val := copyValue(iter.Value())
				if k.Kind() == reflect.String && SensitiveName(k.String()) && !emptyValue(iter.Value()) {
					val = reflect.Zero(t.Elem())
					if t.Elem().Kind() == reflect.Interface {
						val = reflect.ValueOf(Mask)
					} else if t.Elem().Kind() == reflect.String {
						val = reflect.New(t.Elem()).Elem()
						val.SetString(Mask)
					}
				}
				o.SetMapIndex(k, val)
			}
			return o
		case reflect.Slice:
			o := reflect.MakeSlice(t, v.Len(), v.Len())
			seen[identity(v)] = o
			if t.Elem().Kind() == reflect.Uint8 {
				b := []byte(Text(string(v.Bytes())))
				o = reflect.MakeSlice(t, len(b), len(b))
				reflect.Copy(o, reflect.ValueOf(b))
				return o
			}
			for i := 0; i < v.Len(); i++ {
				o.Index(i).Set(copyValue(v.Index(i)))
			}
			return o
		case reflect.Array:
			o := reflect.New(t).Elem()
			for i := 0; i < v.Len(); i++ {
				o.Index(i).Set(copyValue(v.Index(i)))
			}
			return o
		case reflect.String:
			o := reflect.New(t).Elem()
			o.SetString(Text(v.String()))
			return o
		default:
			return v
		}
	}
	v := copyValue(reflect.ValueOf(value))
	if !v.IsValid() {
		return nil
	}
	return v.Interface()
}

// JSON decodes embedded JSON before redaction so replacements cannot corrupt
// quoting, numbers or keys. Invalid input fails closed at the persistence caller.
func JSON(raw []byte) ([]byte, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	if err := d.Decode(&value); err != nil {
		return nil, err
	}
	return json.Marshal(Copy(value))
}

func emptyValue(v reflect.Value) bool {
	for v.IsValid() && v.Kind() == reflect.Interface {
		if v.IsNil() {
			return true
		}
		v = v.Elem()
	}
	return !v.IsValid() || v.IsZero()
}

// JSONSecretPaths retains secret tags across JSON serialization, including
// non-string credentials whose field names do not reveal their sensitivity.
func JSONSecretPaths(value any) map[string]bool {
	paths := map[string]bool{}
	active := map[visit]bool{}
	var walk func(reflect.Value, string)
	walk = func(v reflect.Value, path string) {
		if !v.IsValid() {
			return
		}
		if v.Kind() == reflect.Interface {
			if !v.IsNil() {
				walk(v.Elem(), path)
			}
			return
		}
		if v.Kind() == reflect.Pointer || v.Kind() == reflect.Map || v.Kind() == reflect.Slice {
			if v.IsNil() {
				return
			}
			key := identity(v)
			if active[key] {
				return
			}
			active[key] = true
			defer delete(active, key)
		}
		switch v.Kind() {
		case reflect.Pointer:
			walk(v.Elem(), path)
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				f := v.Type().Field(i)
				if !f.IsExported() {
					continue
				}
				name := strings.Split(f.Tag.Get("json"), ",")[0]
				if name == "-" {
					continue
				}
				if name == "" && f.Anonymous {
					if f.Tag.Get("secret") == "true" {
						paths[path] = true
					} else {
						walk(v.Field(i), path)
					}
					continue
				}
				if name == "" {
					name = f.Name
				}
				child := JSONPath(path, name)
				if f.Tag.Get("secret") == "true" || SensitiveName(f.Name) {
					paths[child] = true
				} else {
					walk(v.Field(i), child)
				}
			}
		case reflect.Map:
			if v.Type().Key().Kind() != reflect.String {
				return
			}
			it := v.MapRange()
			for it.Next() {
				walk(it.Value(), JSONPath(path, it.Key().String()))
			}
		case reflect.Slice, reflect.Array:
			if v.Type().Elem().Kind() == reflect.Uint8 {
				return
			}
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i), JSONPath(path, strconv.Itoa(i)))
			}
		}
	}
	walk(reflect.ValueOf(value), "")
	return paths
}

func JSONPath(parent, key string) string {
	return parent + "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(key)
}
