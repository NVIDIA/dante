// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package report_visualizer

import (
	"encoding/json"
	"net/http"

	"github.com/nvidia/dante/src/dante/pkg/log"
)

type GenericResponse struct {
	Message string `json:"message"`
}

func NotAcceptable(w http.ResponseWriter, req *http.Request) {
	ret(w, req, http.StatusNotAcceptable, "Not acceptable")
}

func Ok(w http.ResponseWriter, req *http.Request) {
	ret(w, req, http.StatusOK, "OK")
}

func ret(w http.ResponseWriter, req *http.Request, status int, msg string) {
	w.WriteHeader(status)
	e := json.NewEncoder(w)
	err := e.Encode(GenericResponse{Message: msg})
	if err != nil {
		log.Error(err.Error())
	}
}
