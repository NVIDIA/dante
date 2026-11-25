// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package virsh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nvidia/dante/src/vm/internal/diagnostic"
)

const (
	MediaPort         uint32 = 4052
	ConfigMediaTarget        = "sdc"
	configMediaSerial        = "ConfigCd"
	// OSMediaTarget is the host BMC's operating system CD. The daemon keeps one
	// medium, at ConfigMediaTarget, so this drive is always empty.
	OSMediaTarget                   = "sdb"
	osMediaSerial                   = "Cd"
	mediaAliasPrefix                = "ua-bmc-mock-vmedia-"
	mediaProtocolVersion            = 1
	maximumMediaResponseBytes       = 16 << 10
	maximumMediaXMLBytes            = 64 << 10
	maximumMediaUploadBytes   int64 = 4 << 30
)

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type mediaOperation uint8

const (
	mediaList mediaOperation = iota + 1
	mediaAttach
	mediaDetach
	mediaUpdate
	mediaAttachEmpty
)

// ownedMediaDrives are the bmc-mock CD-ROM drives, by libvirt target, with the
// serial in each drive's alias. bmc-mock finds them in dumpxml at startup, so
// it does not attach them. A DPU BMC uses only ConfigCd and ignores Cd.
var ownedMediaDrives = []struct{ target, serial string }{
	{OSMediaTarget, osMediaSerial},
	{ConfigMediaTarget, configMediaSerial},
}

func renderMediaDevices() string {
	var output strings.Builder
	output.WriteString("  <devices>\n")
	for _, drive := range ownedMediaDrives {
		output.WriteString("    <disk type=\"file\" device=\"cdrom\">\n" +
			"      <driver name=\"qemu\" type=\"raw\"/>\n" +
			"      <target dev=\"" + drive.target + "\" bus=\"sata\"/>\n" +
			"      <readonly/>\n" +
			"      <alias name=\"" + mediaAliasPrefix + drive.serial + "\"/>\n" +
			"    </disk>\n")
	}
	output.WriteString("  </devices>\n")
	return output.String()
}

type mediaCommand struct {
	operation mediaOperation
	deviceXML string
}

type mediaRequest struct {
	Version   int    `json:"version"`
	Operation string `json:"operation"`
	MediaID   string `json:"media_id,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
}

type mediaDevice struct {
	ID        string `json:"id"`
	Inserted  bool   `json:"inserted"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"size_bytes"`
}

type mediaResponse struct {
	Version int            `json:"version"`
	Device  *mediaDevice   `json:"device,omitempty"`
	Media   *[]mediaDevice `json:"media,omitempty"`
	Error   string         `json:"error,omitempty"`
}

type virtualMediaXML struct {
	XMLName xml.Name `xml:"disk"`
	Type    string   `xml:"type,attr"`
	Device  string   `xml:"device,attr"`
	Driver  struct {
		Name string `xml:"name,attr"`
		Type string `xml:"type,attr"`
	} `xml:"driver"`
	Source *struct {
		Protocol string `xml:"protocol,attr"`
		Name     string `xml:"name,attr"`
		Host     struct {
			Name string `xml:"name,attr"`
			Port string `xml:"port,attr"`
		} `xml:"host"`
	} `xml:"source"`
	Target struct {
		Device string `xml:"dev,attr"`
		Bus    string `xml:"bus,attr"`
	} `xml:"target"`
	ReadOnly *struct{} `xml:"readonly"`
	Alias    struct {
		Name string `xml:"name,attr"`
	} `xml:"alias"`
}

func (c Client) runMediaCommand(ctx context.Context, command mediaCommand) (string, error) {
	switch command.operation {
	case mediaList:
		response, err := c.sendMediaRequest(ctx, mediaRequest{Version: mediaProtocolVersion, Operation: "list"}, nil)
		if err != nil {
			return "", err
		}
		if response.Media == nil {
			return "", &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media list response is invalid"}
		}
		return renderBlockList(*response.Media), nil
	case mediaAttach:
		source, err := mediaSourceFromXML(command.deviceXML)
		if err != nil {
			return "", err
		}
		return "", c.replaceVirtualMedia(ctx, source)
	case mediaDetach:
		return "", c.removeVirtualMedia(ctx)
	case mediaUpdate:
		target, source, err := mediaUpdateFromXML(command.deviceXML)
		if err != nil {
			return "", err
		}
		switch {
		case source != nil:
			return "", c.replaceVirtualMedia(ctx, source)
		case target == ConfigMediaTarget:
			return "", c.removeVirtualMedia(ctx)
		default:
			// The OS CD never holds a medium, so ejecting it changes nothing.
			return "", nil
		}
	case mediaAttachEmpty:
		// Every owned drive is always present (see renderMediaDevices), so
		// attaching an empty one changes nothing.
		target, source, err := mediaUpdateFromXML(command.deviceXML)
		if err != nil {
			return "", err
		}
		if source != nil {
			return "", &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media attach accepts only an empty CD-ROM", Fields: []diagnostic.Field{{Label: "target", Value: target}}}
		}
		return "", nil
	default:
		return "", &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media operation is invalid"}
	}
}

func renderBlockList(media []mediaDevice) string {
	var output strings.Builder
	output.WriteString("Type Device Target Source\n")
	for _, device := range media {
		if device.Inserted {
			output.WriteString("file cdrom " + ConfigMediaTarget + " vm-media://" + device.ID + "\n")
		}
	}
	return output.String()
}

func mediaSourceFromXML(path string) (*url.URL, error) {
	device, err := readMediaXML(path)
	if err != nil {
		return nil, err
	}
	if device.Type != "network" || device.Device != "cdrom" || device.Driver.Name != "qemu" || device.Driver.Type != "raw" || device.Target.Device != ConfigMediaTarget || device.Target.Bus != "sata" || device.ReadOnly == nil || device.Alias.Name != mediaAliasPrefix+configMediaSerial {
		return nil, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media device is not supported"}
	}
	return networkMediaSource(device)
}

// mediaUpdateFromXML reads the CD-ROM XML bmc-mock pipes to update-device or
// attach-device. It returns the drive's target and, when the drive holds a
// medium, its HTTP(S) source; a nil source means an empty drive (eject).
func mediaUpdateFromXML(path string) (string, *url.URL, error) {
	device, err := readMediaXML(path)
	if err != nil {
		return "", nil, err
	}
	owned := false
	for _, drive := range ownedMediaDrives {
		if device.Target.Device == drive.target && device.Alias.Name == mediaAliasPrefix+drive.serial {
			owned = true
		}
	}
	if !owned || device.Device != "cdrom" || device.Driver.Name != "qemu" || device.Driver.Type != "raw" || device.Target.Bus != "sata" {
		return "", nil, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media device is not supported"}
	}
	if device.Source == nil {
		if device.Type != "file" {
			return "", nil, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media device is not supported"}
		}
		return device.Target.Device, nil, nil
	}
	if device.Type != "network" {
		return "", nil, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media source must be an HTTP or HTTPS URL"}
	}
	if device.Target.Device != ConfigMediaTarget {
		return "", nil, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "virtual media target must be " + ConfigMediaTarget + " to hold a medium"}
	}
	source, err := networkMediaSource(device)
	if err != nil {
		return "", nil, err
	}
	return device.Target.Device, source, nil
}

func readMediaXML(path string) (device virtualMediaXML, returnErr error) {
	file, err := os.Open(path) // #nosec G304 -- bmc-mock supplies its generated temporary XML path or /dev/stdin
	if err != nil {
		return virtualMediaXML{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media XML cannot be read", Fields: []diagnostic.Field{{Label: "expected path", Value: path}}, Cause: err}
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media XML cannot be closed", Fields: []diagnostic.Field{{Label: "expected path", Value: path}}, Cause: closeErr})
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return virtualMediaXML{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media XML cannot be inspected", Fields: []diagnostic.Field{{Label: "expected path", Value: path}}, Cause: err}
	}
	if info.Size() > maximumMediaXMLBytes {
		return virtualMediaXML{}, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media XML is too large"}
	}
	// A pipe reports size 0; the reader limit bounds it.
	limited := io.LimitReader(file, maximumMediaXMLBytes+1)
	decoder := xml.NewDecoder(limited)
	if err := decoder.Decode(&device); err != nil {
		return virtualMediaXML{}, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media XML is invalid", Cause: err}
	}
	if err := ensureXMLEOF(decoder); err != nil {
		return virtualMediaXML{}, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media XML is invalid", Cause: err}
	}
	if decoder.InputOffset() > maximumMediaXMLBytes {
		return virtualMediaXML{}, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media XML is too large"}
	}
	return device, nil
}

func networkMediaSource(device virtualMediaXML) (*url.URL, error) {
	if device.Source == nil {
		return nil, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media source is invalid"}
	}
	if device.Source.Protocol != "http" && device.Source.Protocol != "https" {
		return nil, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media source protocol is not supported"}
	}
	host := strings.TrimSpace(device.Source.Host.Name)
	if host == "" || strings.ContainsAny(host, "/?#@") || !strings.HasPrefix(device.Source.Name, "/") {
		return nil, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media source is invalid"}
	}
	port := device.Source.Host.Port
	if port == "" {
		if device.Source.Protocol == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	portNumber, err := strconv.ParseUint(port, 10, 16)
	if err != nil || portNumber == 0 {
		return nil, &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media source port is invalid"}
	}
	return &url.URL{Scheme: device.Source.Protocol, Host: net.JoinHostPort(host, port), Path: device.Source.Name}, nil
}

func ensureXMLEOF(decoder *xml.Decoder) error {
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if characters, ok := token.(xml.CharData); ok && strings.TrimSpace(string(characters)) == "" {
			continue
		}
		if _, ok := token.(xml.Comment); ok {
			continue
		}
		return errors.New("virtual media XML contains trailing data")
	}
}

func (c Client) replaceVirtualMedia(ctx context.Context, source *url.URL) (returnErr error) {
	path, size, digest, err := c.downloadVirtualMedia(ctx, source)
	if err != nil {
		return err
	}
	defer func() {
		if cleanupErr := os.Remove(path); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) { // #nosec G703 -- downloadVirtualMedia returns an os.CreateTemp path, independent of the remote media filename.
			returnErr = errors.Join(returnErr, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "temporary BMC virtual media cannot be removed", Cause: cleanupErr})
		}
	}()
	listed, err := c.sendMediaRequest(ctx, mediaRequest{Version: mediaProtocolVersion, Operation: "list"}, nil)
	if err != nil {
		return err
	}
	if listed.Media == nil {
		return &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media list response is invalid"}
	}
	if len(*listed.Media) == 1 {
		existing := (*listed.Media)[0]
		if existing.ID != "" && existing.Inserted && existing.SHA256 == digest && existing.SizeBytes == size {
			return nil
		}
	}
	if err := c.removeListedVirtualMedia(ctx, *listed.Media); err != nil {
		return err
	}
	file, err := os.Open(path) // #nosec G304,G703 -- downloadVirtualMedia returns an os.CreateTemp path containing the bounded downloaded media.
	if err != nil {
		return &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media cannot be opened for upload", Cause: err}
	}
	created, requestErr := c.sendMediaRequest(ctx, mediaRequest{Version: mediaProtocolVersion, Operation: "create", SizeBytes: size, SHA256: digest}, file)
	closeErr := file.Close()
	if err := errors.Join(requestErr, closeErr); err != nil {
		return &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media cannot be uploaded", Cause: err}
	}
	if created.Device == nil || strings.TrimSpace(created.Device.ID) == "" {
		return &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media create response is invalid"}
	}
	if _, err := c.sendMediaRequest(ctx, mediaRequest{Version: mediaProtocolVersion, Operation: "insert", MediaID: created.Device.ID}, nil); err != nil {
		_, cleanupErr := c.sendMediaRequest(ctx, mediaRequest{Version: mediaProtocolVersion, Operation: "destroy", MediaID: created.Device.ID}, nil)
		return errors.Join(err, cleanupErr)
	}
	return nil
}

func (c Client) removeVirtualMedia(ctx context.Context) error {
	listed, err := c.sendMediaRequest(ctx, mediaRequest{Version: mediaProtocolVersion, Operation: "list"}, nil)
	if err != nil {
		return err
	}
	if listed.Media == nil {
		return &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media list response is invalid"}
	}
	return c.removeListedVirtualMedia(ctx, *listed.Media)
}

func (c Client) removeListedVirtualMedia(ctx context.Context, media []mediaDevice) error {
	for _, existing := range media {
		if strings.TrimSpace(existing.ID) == "" {
			return &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media list response is invalid"}
		}
		if existing.Inserted {
			if _, err := c.sendMediaRequest(ctx, mediaRequest{Version: mediaProtocolVersion, Operation: "eject", MediaID: existing.ID}, nil); err != nil {
				return err
			}
		}
		if _, err := c.sendMediaRequest(ctx, mediaRequest{Version: mediaProtocolVersion, Operation: "destroy", MediaID: existing.ID}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (c Client) downloadVirtualMedia(ctx context.Context, source *url.URL) (path string, size int64, digest string, returnErr error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source.String(), nil)
	if err != nil {
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media download request is invalid", Cause: err}
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: c.requestDeadline(),
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return errors.New("redirects are not permitted")
			},
		}
	}
	response, err := client.Do(request)
	if err != nil {
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media cannot be downloaded", Cause: err}
	}
	defer func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media download cannot be closed", Cause: closeErr})
		}
	}()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media download was rejected", Fields: []diagnostic.Field{{Label: "HTTP status", Value: response.Status}}}
	}
	if response.ContentLength > maximumMediaUploadBytes {
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media is too large"}
	}
	file, err := os.CreateTemp("", "vm-bmc-media-*.img")
	if err != nil {
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "temporary BMC virtual media cannot be created", Cause: err}
	}
	temporaryPath := file.Name()
	keep := false
	closed := false
	defer func() {
		if !closed {
			if closeErr := file.Close(); closeErr != nil {
				returnErr = errors.Join(returnErr, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "temporary BMC virtual media cannot be closed", Cause: closeErr})
			}
		}
		if !keep {
			if cleanupErr := os.Remove(temporaryPath); cleanupErr != nil && !errors.Is(cleanupErr, os.ErrNotExist) {
				returnErr = errors.Join(returnErr, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "temporary BMC virtual media cannot be removed", Cause: cleanupErr})
			}
		}
	}()
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(response.Body, maximumMediaUploadBytes+1))
	if err != nil {
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media cannot be downloaded", Cause: err}
	}
	if written > maximumMediaUploadBytes {
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media is too large"}
	}
	if response.ContentLength >= 0 && written != response.ContentLength {
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media download is incomplete"}
	}
	if written == 0 {
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeInvalidInput, Summary: "BMC virtual media is empty"}
	}
	if err := file.Sync(); err != nil {
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "temporary BMC virtual media cannot be finalized", Cause: err}
	}
	if closeErr := file.Close(); closeErr != nil {
		closed = true
		return "", 0, "", &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "temporary BMC virtual media cannot be closed", Cause: closeErr}
	}
	closed = true
	keep = true
	return temporaryPath, written, hex.EncodeToString(hash.Sum(nil)), nil
}

func (c Client) sendMediaRequest(ctx context.Context, request mediaRequest, body io.Reader) (response mediaResponse, returnErr error) {
	if c.Dialer == nil {
		return mediaResponse{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media shim is unavailable"}
	}
	hostCID := c.HostCID
	if hostCID == 0 {
		hostCID = HostCID
	}
	port := c.MediaPort
	if port == 0 {
		port = MediaPort
	}
	deadline := c.requestDeadline()
	requestCtx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	connection, err := c.Dialer.DialContext(requestCtx, hostCID, port)
	if err != nil {
		return mediaResponse{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media socket cannot be connected", Fields: []diagnostic.Field{{Label: "host vsock endpoint", Value: fmt.Sprintf("%d:%d", hostCID, port)}}, Cause: err}
	}
	defer func() {
		if closeErr := connection.Close(); closeErr != nil {
			returnErr = errors.Join(returnErr, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media socket cannot be closed", Cause: closeErr})
		}
	}()
	if err := connection.SetDeadline(time.Now().Add(deadline)); err != nil {
		return mediaResponse{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media socket deadline cannot be set", Cause: err}
	}
	if err := json.NewEncoder(connection).Encode(request); err != nil {
		return mediaResponse{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media request cannot be sent", Cause: err}
	}
	if body != nil {
		written, err := io.Copy(connection, body)
		if err != nil {
			return mediaResponse{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media content cannot be sent", Cause: err}
		}
		if written != request.SizeBytes {
			return mediaResponse{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media content size changed during upload"}
		}
	}
	decoder := json.NewDecoder(io.LimitReader(connection, maximumMediaResponseBytes+1))
	if err := decoder.Decode(&response); err != nil {
		return mediaResponse{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media response cannot be read", Cause: err}
	}
	if decoder.InputOffset() > maximumMediaResponseBytes || response.Version != mediaProtocolVersion {
		return mediaResponse{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media response is invalid"}
	}
	if response.Error != "" {
		return mediaResponse{}, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "BMC virtual media request was rejected", Fields: []diagnostic.Field{{Label: "daemon response", Value: response.Error}}}
	}
	return response, nil
}

func (c Client) requestDeadline() time.Duration {
	if c.Deadline > 0 {
		return c.Deadline
	}
	return powerRequestTimeout
}
