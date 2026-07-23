// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"reflect"
	"strconv"
)

const maxRandomizeDepth = 12
const defaultRandomizeSeed int64 = 1337
const randomizeSeedEnv = "DANTE_GLOBAL_RANDOMIZE_SEED"

// RandomizeStruct mutates an input struct pointer with randomized field values.
func RandomizeStruct(target interface{}) error {
	seed, err := deriveSeed(target)
	if err != nil {
		return err
	}
	return RandomizeStructWithSeed(target, seed)
}

// RandomizeStructWithSeed mutates an input struct pointer with randomized field values using a provided seed.
func RandomizeStructWithSeed(target interface{}, seed int64) error {
	if target == nil {
		return fmt.Errorf("target cannot be nil")
	}

	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return fmt.Errorf("target must be a non-nil pointer to struct")
	}
	if v.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("target must point to a struct")
	}

	r := rand.New(rand.NewSource(seed))
	randomizeValue(v.Elem(), r, 0)
	return nil
}

func deriveSeed(target interface{}) (int64, error) {
	if target == nil {
		return 0, fmt.Errorf("target cannot be nil")
	}
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return 0, fmt.Errorf("target must be a non-nil pointer to struct")
	}
	if v.Elem().Kind() != reflect.Struct {
		return 0, fmt.Errorf("target must point to a struct")
	}

	baseSeed := defaultRandomizeSeed
	if raw := os.Getenv(randomizeSeedEnv); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid %s value %q: %w", randomizeSeedEnv, raw, err)
		}
		baseSeed = parsed
	}

	// Mix the type identity into the seed so different response structs get distinct stable values.
	h := fnv.New32a()
	_, _ = h.Write([]byte(v.Elem().Type().String()))
	return baseSeed ^ int64(h.Sum32()), nil
}

func randomizeValue(v reflect.Value, r *rand.Rand, depth int) {
	if depth > maxRandomizeDepth || !v.IsValid() {
		return
	}

	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			field := v.Field(i)
			if !field.CanSet() {
				continue
			}
			randomizeValue(field, r, depth+1)
		}
	case reflect.String:
		v.SetString(fmt.Sprintf("mock-%08x", r.Uint32()))
	case reflect.Bool:
		v.SetBool(r.Intn(2) == 0)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(int64(r.Intn(1000) + 1))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(uint64(r.Intn(1000) + 1))
	case reflect.Float32, reflect.Float64:
		v.SetFloat(r.Float64() * 1000)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		randomizeValue(s.Index(0), r, depth+1)
		v.Set(s)
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			randomizeValue(v.Index(i), r, depth+1)
		}
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		k := reflect.New(v.Type().Key()).Elem()
		val := reflect.New(v.Type().Elem()).Elem()
		randomizeValue(k, r, depth+1)
		randomizeValue(val, r, depth+1)
		if k.IsValid() {
			m.SetMapIndex(k, val)
		}
		v.Set(m)
	case reflect.Ptr:
		ptr := reflect.New(v.Type().Elem())
		randomizeValue(ptr.Elem(), r, depth+1)
		v.Set(ptr)
	case reflect.Interface:
		v.Set(reflect.ValueOf(fmt.Sprintf("mock-%08x", r.Uint32())))
	}
}
