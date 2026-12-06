package backend

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"

	gphotoclient "app/internal/gphotos"
	"app/internal/uploadcore"
)

type syncTarget struct {
	email string
	api   *Api
}

func newSyncTarget(email string) (*syncTarget, error) {
	api, err := NewApiForAccount(email)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", email, err)
	}
	return &syncTarget{email: api.account, api: api}, nil
}

func (t *syncTarget) Account() string { return t.email }

func (t *syncTarget) FindByHash(ctx context.Context, sha1 []byte) (string, error) {
	return t.api.FindRemoteMediaByHash(ctx, sha1)
}

func (t *syncTarget) Upload(ctx context.Context, path, fileName string, sha1 []byte, timestamp int64, progress func(done, total int64)) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	live := CurrentConfig()
	return uploadcore.UploadFile(ctx, path, uploadcore.Options{
		API: t.api,
		Sink: func(status, _ string, uploaded, total int64, _ int) {
			if progress != nil && status == "uploading" {
				progress(uploaded, total)
			}
		},
		Device:          gphotoclient.DeviceFromFlags(live.Saver, live.UseQuota),
		FileName:        fileName,
		FileSize:        st.Size(),
		SHA1Hash:        sha1,
		SHA1B64:         base64.StdEncoding.EncodeToString(sha1),
		UploadTimestamp: timestamp,
	})
}
