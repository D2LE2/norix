package db

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// An upload in parts (#484): the agent does not know the size before it ends, and it needs no copy on its
// disk. S3 accepts 10,000 parts, and the agent sends 16 MiB in each one: 156 GiB.
const maxUploadParts = 10000

func startUpload(ctx context.Context, key string) (string, error) {
	body, err := callS3(ctx, http.MethodPost, key, url.Values{"uploads": {""}}, nil)
	if err != nil {
		return "", err
	}
	var answer struct{ UploadId string }
	if err := xml.Unmarshal(body, &answer); err != nil || answer.UploadId == "" {
		return "", errors.New("S3 did not start the upload")
	}
	return answer.UploadId, nil
}

func presignPart(key, uploadID string, part int32) (string, error) {
	return presignS3Query(http.MethodPut, key, url.Values{"partNumber": {strconv.Itoa(int(part))}, "uploadId": {uploadID}}, time.Now(), time.Hour)
}

func finishUpload(ctx context.Context, key, uploadID string, etags []string) error {
	type part struct {
		PartNumber int
		ETag       string
	}
	request := struct {
		XMLName xml.Name `xml:"CompleteMultipartUpload"`
		Part    []part
	}{}
	for i, etag := range etags {
		request.Part = append(request.Part, part{i + 1, etag})
	}
	payload, err := xml.Marshal(request)
	if err != nil {
		return err
	}
	body, err := callS3(ctx, http.MethodPost, key, url.Values{"uploadId": {uploadID}}, payload)
	if err != nil {
		return err
	}
	// S3 can answer 200 and write the error in the body.
	if strings.Contains(string(body), "<Error>") {
		return fmt.Errorf("S3 did not accept the file: %s", truncate(string(body), 300))
	}
	return nil
}

func abortUpload(ctx context.Context, key, uploadID string) error {
	_, err := callS3(ctx, http.MethodDelete, key, url.Values{"uploadId": {uploadID}}, nil)
	return err
}

func callS3(ctx context.Context, method, key string, query url.Values, payload []byte) ([]byte, error) {
	target, err := presignS3Query(method, key, query, time.Now(), 5*time.Minute)
	if err != nil {
		return nil, fmt.Errorf("S3: %w", err)
	}
	// S3 joins the parts before it answers.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("S3: the address is not valid")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		// The error of the client has the URL, which is a temporary key.
		return nil, errors.New("S3 does not answer")
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if response.StatusCode/100 != 2 {
		return nil, fmt.Errorf("S3 answered %s: %s", response.Status, truncate(strings.TrimSpace(string(body)), 300))
	}
	return body, nil
}
