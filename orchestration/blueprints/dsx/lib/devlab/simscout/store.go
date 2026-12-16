// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Record contains private machine credentials. It is never an HTTP response.
type Record struct {
	DPUDiscoveryActive bool            `json:"dpu_discovery_active,omitempty"`
	DPUDiscoveryCycle  uint64          `json:"dpu_discovery_cycle,omitempty"`
	DiscoveryRevision  string          `json:"discovery_revision,omitempty"`
	AppliedNetwork     map[string]any  `json:"applied_network,omitempty"`
	Completed          map[string]bool `json:"completed,omitempty"`
	Identity           string          `json:"identity"`
	Stage              string          `json:"stage"`
	MachineID          string          `json:"machine_id,omitempty"`
	Certificate        []byte          `json:"certificate,omitempty"`
	Key                []byte          `json:"key,omitempty"`
	Action             string          `json:"action,omitempty"`
	LastBoot           string          `json:"last_boot,omitempty"`
	LastError          string          `json:"last_error,omitempty"`
}

type Store struct {
	dir  string
	lock *os.File
}

func OpenStore(dir string) (*Store, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	info, e := os.Lstat(dir)
	if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("state must be a private real directory")
	}
	f, e := os.OpenFile(filepath.Join(dir, "owner.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, fmt.Errorf("another Scout owns this state directory")
	}
	return &Store{dir: dir, lock: f}, nil
}
func (s *Store) Close() error { return s.lock.Close() }
func (s *Store) read(name string, v any) error {
	p := filepath.Join(s.dir, name)
	i, e := os.Lstat(p)
	if e != nil {
		return e
	}
	if !i.Mode().IsRegular() || i.Mode().Perm()&0077 != 0 {
		return fmt.Errorf("state file must be private and regular")
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func (s *Store) write(name string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(s.dir, ".pending-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Rename(f.Name(), filepath.Join(s.dir, name)); e != nil {
		return e
	}
	d, e := os.Open(s.dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
func (s *Store) load(h Host) (Record, error) {
	var r Record
	e := s.read(digest(h.Label)+".json", &r)
	if os.IsNotExist(e) {
		return Record{Identity: digest(h), Stage: "prepared"}, nil
	}
	if e != nil {
		return r, e
	}
	if r.Identity != digest(h) {
		return r, fmt.Errorf("saved machine identity differs")
	}
	if r.Stage == "sending" || r.Action != "" {
		r.Stage = "unknown"
		r.LastError = "uncertain prior mutation requires reconciliation"
	}
	return r, nil
}
func (s *Store) save(h Host, r Record) error { return s.write(digest(h.Label)+".json", r) }
