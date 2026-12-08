package s3

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"

	"github.com/Ervisio/ErvisioRepo/internal/storage/blob"
)

// Conditional writes with If-Match.
//
// HTTP puts the ETag in quotes, and AWS S3, R2 and MinIO compare it that way.
// Ceph RGW (Hetzner Object Storage) compares the header byte for byte with
// the ETag it stores without quotes: a quoted If-Match never matches there,
// so every compare-and-swap answered 412. Before a conditional write the
// current ETag is checked; when a write is then refused although the object
// still has the expected ETag, it is sent once more with the other form, and
// the form that worked is used first from then on.

func bareETag(etag string) string { return strings.Trim(strings.TrimSpace(etag), `"`) }

func quotedETag(etag string) string { return `"` + bareETag(etag) + `"` }

// ifMatchForms returns the If-Match values for etag, the preferred one first.
func (s *Store) ifMatchForms(etag string) [2]string {
	if s.bareIfMatch.Load() {
		return [2]string{bareETag(etag), quotedETag(etag)}
	}
	return [2]string{quotedETag(etag), bareETag(etag)}
}

// checkIfMatch fails with blob.ErrPreconditionFailed unless key exists with
// the ETag etag. It also covers the implementations (MinIO) that accept
// If-Match on a missing object instead of answering 404 or 412.
func (s *Store) checkIfMatch(ctx context.Context, key, etag string) error {
	info, err := s.Stat(ctx, key)
	switch {
	case errors.Is(err, blob.ErrNotFound):
		return fmt.Errorf("s3 %s: put %s: object missing: %w", s.opts.Name, key, blob.ErrPreconditionFailed)
	case err != nil:
		return err
	case bareETag(info.ETag) != bareETag(etag):
		return fmt.Errorf("s3 %s: put %s: etag changed: %w", s.opts.Name, key, blob.ErrPreconditionFailed)
	}
	return nil
}

// condWrite runs write with the condition c as If-Match and If-None-Match
// headers, and maps its error. A refused If-Match is retried once with the
// other ETag form when the object still has the expected ETag.
func (s *Store) condWrite(ctx context.Context, op, key string, c blob.Condition, write func(ifMatch, ifNoneMatch *string) error) error {
	var ifNoneMatch *string
	if c.IfNoneMatch {
		ifNoneMatch = aws.String("*")
	}
	if c.IfMatch == "" {
		if err := write(nil, ifNoneMatch); err != nil {
			return s.mapCondErr(op, key, err, c)
		}
		return nil
	}
	forms := s.ifMatchForms(c.IfMatch)
	err := write(aws.String(forms[0]), ifNoneMatch)
	if err == nil {
		return nil
	}
	err = s.mapCondErr(op, key, err, c)
	if !errors.Is(err, blob.ErrPreconditionFailed) {
		return err
	}
	if s.checkIfMatch(ctx, key, c.IfMatch) != nil {
		return err // a real conflict
	}
	if err := write(aws.String(forms[1]), ifNoneMatch); err != nil {
		return s.mapCondErr(op, key, err, c)
	}
	s.bareIfMatch.Store(forms[1] == bareETag(c.IfMatch))
	return nil
}
