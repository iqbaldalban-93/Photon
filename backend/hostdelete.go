package backend

import "app/internal/hostdelete"

func deleteFileFromHost(path string, permanent bool) error { return hostdelete.Delete(path, permanent) }
