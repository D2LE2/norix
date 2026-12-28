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

func (s *backupStore) startUpload(ctx context.Context, key string) (string, error) {
	body, err := s.call(ctx, http.MethodPost, key, url.Values{"uploads": {""}}, nil)
	if err != nil {
		return "", err
	}
	var answer struct{ UploadId string }
	if err := xml.Unmarshal(body, &answer); err != nil || answer.UploadId == "" {
		return "", errors.New("S3 did not start the upload")
	}
	return answer.UploadId, nil
}

func (s *backupStore) presignPart(key, uploadID string, part int32) (string, error) {
	return s.presign(http.MethodPut, key, partQuery(uploadID, part), time.Now(), time.Hour)
}

func partQuery(uploadID string, part int32) url.Values {
	return url.Values{"partNumber": {strconv.Itoa(int(part))}, "uploadId": {uploadID}}
}

func (s *backupStore) finishUpload(ctx context.Context, key, uploadID string, etags []string) error {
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
	body, err := s.call(ctx, http.MethodPost, key, url.Values{"uploadId": {uploadID}}, payload)
	if err != nil {
		return err
	}
	// S3 can answer 200 and write the error in the body.
	var answer struct{ Code string }
	if strings.Contains(string(body), "<Error>") {
		_ = xml.Unmarshal(body, &answer)
		return fmt.Errorf("S3 did not accept the file: %s", s3Code.FindString(answer.Code))
	}
	return nil
}

func (s *backupStore) abortUpload(ctx context.Context, key, uploadID string) error {
	_, err := s.call(ctx, http.MethodDelete, key, url.Values{"uploadId": {uploadID}}, nil)
	return err
}

// s3Error is an answer that is not 2xx.
type s3Error struct {
	status       int
	code, region string
	text         string
}

func (e *s3Error) Error() string { return e.text }

// open sends a request, and returns the answer when it is good.
func (s *backupStore) open(ctx context.Context, method, key string, query url.Values, payload io.Reader, size int64) (*http.Response, error) {
	target, err := s.presign(method, key, query, time.Now(), 5*time.Minute)
	if err != nil {
		return nil, fmt.Errorf("S3: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return nil, errors.New("S3: the address is not valid")
	}
	request.ContentLength = size
	response, err := s.client().Do(request)
	if err != nil {
		// The error of the client has the URL, which is a temporary key.
		return nil, errors.New("S3 does not answer")
	}
	if response.StatusCode/100 == 2 {
		return response, nil
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	var answer struct{ Code, Region string }
	_ = xml.Unmarshal(body, &answer)
	if !s3Code.MatchString(answer.Code) {
		answer.Code = ""
	}
	// Only the code, never the body: a person can write the address of any server.
	return nil, &s3Error{response.StatusCode, answer.Code, answer.Region, strings.TrimSpace(fmt.Sprintf("S3 answered %d %s", response.StatusCode, answer.Code))}
}

func (s *backupStore) call(ctx context.Context, method, key string, query url.Values, payload []byte) ([]byte, error) {
	// S3 joins the parts before it answers.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	response, err := s.open(ctx, method, key, query, bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	return body, nil
}

func (s *backupStore) delete(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, err := s.call(ctx, http.MethodDelete, key, nil, nil)
	var answer *s3Error
	if errors.As(err, &answer) && answer.status == http.StatusNotFound {
		return nil
	}
	return err
}
