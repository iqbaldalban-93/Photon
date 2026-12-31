//go:build !console

package backend

import "github.com/wailsapp/wails/v3/pkg/application"

func init() {
	application.RegisterEvent[UploadBatchStart](EventUploadStart)
	application.RegisterEvent[application.Void](EventUploadStop)
	application.RegisterEvent[FileUploadResult](EventFileStatus)
	application.RegisterEvent[ThreadStatus](EventThreadStatus)
	application.RegisterEvent[PreflightWarning](EventUploadWarning)
	application.RegisterEvent[application.Void](EventUploadCancel)
	application.RegisterEvent[application.Void](EventUploadPause)
	application.RegisterEvent[application.Void](EventUploadResume)
	application.RegisterEvent[bool](EventUploadPauseState)
	application.RegisterEvent[int64](EventUploadTotalBytes)
	application.RegisterEvent[int64](EventUploadTotalBytesDelta)
	application.RegisterEvent[StartUploadEvent](EventStartUpload)
	application.RegisterEvent[UploadQueuedEvent](EventUploadQueued)
	application.RegisterEvent[AlbumStatus](EventAlbumProgress)
	application.RegisterEvent[AlbumStatus](EventAlbumComplete)
	application.RegisterEvent[AlbumError](EventAlbumError)
	application.RegisterEvent[SkipFileEvent](EventSkipFile)
	application.RegisterEvent[ResumeUploadEvent](EventResumeUpload)
	application.RegisterEvent[CancelQueuedFileEvent](EventCancelQueuedFile)
	application.RegisterEvent[QueuedFileCancelledEvent](EventQueuedFileCancelled)
	application.RegisterEvent[UploadConcurrencyStatus](EventUploadConcurrency)
	application.RegisterEvent[UploadPreflightProgress](EventUploadPreflightProgress)
	application.RegisterEvent[application.Void](EventCheckResumableBatch)
	application.RegisterEvent[ResumableBatchInfo](EventResumableBatchFound)
	application.RegisterEvent[WatcherBatchEvent](EventWatcherBatchStarted)
	application.RegisterEvent[WatcherBatchEvent](EventRetryBatchStarted)
	application.RegisterEvent[int](EventUploadAutoRetry)
}
