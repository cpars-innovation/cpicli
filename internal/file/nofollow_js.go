package file

// A browser's in-memory file system (GOOS=js) has no symlinks.
const syscallNoFollow = 0
