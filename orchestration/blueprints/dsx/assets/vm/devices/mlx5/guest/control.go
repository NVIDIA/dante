// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package guest implements the client for the device's control
// BAR. Firmware commands and Ethernet traffic still use the mlx5 client BAR.
package guest

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/nvidia/dante/src/vm/devices/mlx5/control"
	"github.com/nvidia/dante/src/vm/internal/diagnostic"
)

type Registers interface {
	Read(offset uint64) (uint64, error)
	Write(offset, value uint64) error
}

func failure(summary string, cause error) error {
	return &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: summary, Cause: cause}
}

func checkRole(registers Registers) error {
	id, err := registers.Read(control.Identity)
	if err != nil {
		return err
	}
	role, err := registers.Read(control.Attachment)
	if err != nil {
		return err
	}
	if id != control.Signature || (control.Role(role) != control.Host && control.Role(role) != control.DPU) {
		return &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "Device control BAR has the wrong interface or attachment role"}
	}
	return nil
}

func readWire(registers Registers, offset uint64) ([control.WireSize]byte, error) {
	var result [control.WireSize]byte
	for i := 0; i < len(result); i += 8 {
		value, err := registers.Read(offset + uint64(i))
		if err != nil {
			return result, err
		}
		binary.LittleEndian.PutUint64(result[i:i+8], value)
	}
	return result, nil
}

func writeWire(registers Registers, offset uint64, data [control.WireSize]byte) error {
	for i := 0; i < len(data); i += 8 {
		if err := registers.Write(offset+uint64(i), binary.LittleEndian.Uint64(data[i:i+8])); err != nil {
			return err
		}
	}
	return nil
}

// Exchange submits one command. A timeout after submission has an uncertain
// outcome: query state after recovery before deciding whether to retry a change.
func Exchange(ctx context.Context, registers Registers, request control.Request) (control.Response, error) {
	if err := ctx.Err(); err != nil {
		return control.Response{}, &diagnostic.Error{Code: diagnostic.CodeTimeout, Summary: "Device control request was canceled before submission", Cause: err}
	}
	if err := checkRole(registers); err != nil {
		return control.Response{}, err
	}
	state, err := registers.Read(control.State)
	if err != nil {
		return control.Response{}, err
	}
	if state != control.Idle {
		return control.Response{}, &diagnostic.Error{Code: diagnostic.CodeConflict, Summary: "Device client control mailbox is busy", Hint: "finish the outstanding request or reset its client function before issuing another command"}
	}
	if err := writeWire(registers, control.Input, request.Encode()); err != nil {
		return control.Response{}, err
	}
	if err := registers.Write(control.Doorbell, control.Submit); err != nil {
		return control.Response{}, err
	}
	timer := time.NewTicker(5 * time.Millisecond)
	defer timer.Stop()
	for {
		state, err := registers.Read(control.State)
		if err != nil {
			return control.Response{}, err
		}
		switch state {
		case control.Ready:
			wire, err := readWire(registers, control.Output)
			if err != nil {
				return control.Response{}, err
			}
			response, valid := control.DecodeResponse(wire[:])
			if !valid || response.ID != request.ID || response.Operation != request.Operation {
				return control.Response{}, &diagnostic.Error{Code: diagnostic.CodeCorrupt, Summary: "Device control response does not match the request"}
			}
			if err := registers.Write(control.Doorbell, control.Acknowledge); err != nil {
				return control.Response{}, err
			}
			return response, nil
		case control.Fault:
			result, err := registers.Read(control.Result)
			if err != nil {
				return control.Response{}, err
			}
			if err := registers.Write(control.Doorbell, control.Acknowledge); err != nil {
				return control.Response{}, err
			}
			return control.Response{}, failure("Device control request could not be queued", fmt.Errorf("transport result %d", result))
		case control.Busy:
		default:
			return control.Response{}, failure("Device client control mailbox lost the request", nil)
		}
		select {
		case <-ctx.Done():
			return control.Response{}, &diagnostic.Error{Code: diagnostic.CodeTimeout, Summary: "Device control request did not complete", Hint: "query device state after recovery; a submitted change may already have been applied", Cause: errors.Join(ctx.Err(), registers.Write(control.Doorbell, control.Abandon))}
		case <-timer.C:
		}
	}
}
