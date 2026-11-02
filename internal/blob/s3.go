package blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// S3Config agrupa lo necesario para hablar con un almacenamiento compatible
// con S3 (Garage, MinIO, R2...).
type S3Config struct {
	Endpoint  string
	Bucket    string
	AccessKey string
	SecretKey string
	Region    string
	PathStyle bool
}

// S3 guarda los objetos en un bucket compatible con S3 usando multipart.
type S3 struct {
	cfg     S3Config
	client  *s3.Client
	mu      sync.Mutex
	uploads map[string]string // key -> uploadID en curso
}

// NewS3 construye el almacenamiento S3 y comprueba que el bucket responde.
func NewS3(ctx context.Context, cfg S3Config) (*S3, error) {
	if cfg.Region == "" {
		cfg.Region = "garage"
	}
	awscfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(cfg.Region),
		awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		),
	)
	if err != nil {
		return nil, err
	}

	client := s3.NewFromConfig(awscfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(cfg.Endpoint)
		o.UsePathStyle = cfg.PathStyle
		// Garage no soporta los checksums que el SDK añade por defecto, y el
		// cuerpo que llega del HTTP no es rebobinable: sin esto, UploadPart
		// falla al intentar calcular el hash del payload.
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
		o.APIOptions = append(o.APIOptions, v4.SwapComputePayloadSHA256ForUnsignedPayloadMiddleware)
	})

	s := &S3{cfg: cfg, client: client, uploads: map[string]string{}}

	// Falla pronto si el endpoint, las credenciales o el bucket no sirven.
	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(cfg.Bucket)}); err != nil {
		return nil, fmt.Errorf("bucket %q no accesible en %s: %w", cfg.Bucket, cfg.Endpoint, err)
	}
	return s, nil
}

// PutPart sube un trozo del objeto.
func (s *S3) PutPart(ctx context.Context, key string, n int, offset, size int64, r io.Reader) error {
	id, err := s.uploadID(ctx, key)
	if err != nil {
		return err
	}
	_, err = s.client.UploadPart(ctx, &s3.UploadPartInput{
		Bucket:        aws.String(s.cfg.Bucket),
		Key:           aws.String(key),
		UploadId:      aws.String(id),
		PartNumber:    aws.Int32(int32(n)),
		Body:          r,
		ContentLength: aws.Int64(size),
	})
	return err
}

// Complete cierra el multipart pidiendo a S3 los ETag de los trozos subidos.
func (s *S3) Complete(ctx context.Context, key string, size int64) error {
	id, err := s.findUpload(ctx, key)
	if err != nil {
		return err
	}
	if id == "" {
		return errors.New("no hay una subida multipart en curso para esa clave")
	}

	p := s3.NewListPartsPaginator(s.client, &s3.ListPartsInput{
		Bucket:   aws.String(s.cfg.Bucket),
		Key:      aws.String(key),
		UploadId: aws.String(id),
	})

	var parts []types.CompletedPart
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return err
		}
		for _, part := range page.Parts {
			parts = append(parts, types.CompletedPart{
				ETag:       part.ETag,
				PartNumber: part.PartNumber,
			})
		}
	}
	if len(parts) == 0 {
		return errors.New("la subida no tiene trozos")
	}
	sort.Slice(parts, func(i, j int) bool {
		return aws.ToInt32(parts[i].PartNumber) < aws.ToInt32(parts[j].PartNumber)
	})

	_, err = s.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket:          aws.String(s.cfg.Bucket),
		Key:             aws.String(key),
		UploadId:        aws.String(id),
		MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
	})
	if err != nil {
		return err
	}
	s.forget(key)
	return nil
}

// Open abre el objeto para lectura.
func (s *S3) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}

// Delete borra el objeto y aborta cualquier subida multipart que quedara a medias.
func (s *S3) Delete(ctx context.Context, key string) error {
	s.abortUploads(ctx, key)
	s.forget(key)

	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.cfg.Bucket),
		Key:    aws.String(key),
	})
	return err
}

// uploadID devuelve el multipart en curso o crea uno nuevo.
func (s *S3) uploadID(ctx context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if id, ok := s.uploads[key]; ok {
		return id, nil
	}

	p := s3.NewListMultipartUploadsPaginator(s.client, &s3.ListMultipartUploadsInput{
		Bucket: aws.String(s.cfg.Bucket),
		Prefix: aws.String(key),
	})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return "", err
		}
		for _, u := range page.Uploads {
			if aws.ToString(u.Key) == key {
				s.uploads[key] = aws.ToString(u.UploadId)
				return s.uploads[key], nil
			}
		}
	}

	out, err := s.client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(s.cfg.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return "", err
	}
	s.uploads[key] = aws.ToString(out.UploadId)
	return s.uploads[key], nil
}

// findUpload busca el multipart en curso sin crear uno.
func (s *S3) findUpload(ctx context.Context, key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if id, ok := s.uploads[key]; ok {
		return id, nil
	}

	p := s3.NewListMultipartUploadsPaginator(s.client, &s3.ListMultipartUploadsInput{
		Bucket: aws.String(s.cfg.Bucket),
		Prefix: aws.String(key),
	})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return "", err
		}
		for _, u := range page.Uploads {
			if aws.ToString(u.Key) == key {
				s.uploads[key] = aws.ToString(u.UploadId)
				return s.uploads[key], nil
			}
		}
	}
	return "", nil
}

// abortUploads cancela los multipart huérfanos de esa clave (no falla si no hay).
func (s *S3) abortUploads(ctx context.Context, key string) {
	p := s3.NewListMultipartUploadsPaginator(s.client, &s3.ListMultipartUploadsInput{
		Bucket: aws.String(s.cfg.Bucket),
		Prefix: aws.String(key),
	})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return
		}
		for _, u := range page.Uploads {
			if aws.ToString(u.Key) != key {
				continue
			}
			_, _ = s.client.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{
				Bucket:   aws.String(s.cfg.Bucket),
				Key:      aws.String(key),
				UploadId: u.UploadId,
			})
		}
	}
}

func (s *S3) forget(key string) {
	s.mu.Lock()
	delete(s.uploads, key)
	s.mu.Unlock()
}
