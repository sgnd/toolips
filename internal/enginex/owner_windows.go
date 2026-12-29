package enginex

import "io/fs"

// ownedByMe is true on Windows: the engines folder is in the user's
// profile, whose access rules let only that user write.
func ownedByMe(fs.FileInfo) bool { return true }
