package capture

import "os"

// CaptureText sends the entire formatted record through the same scanner and
// quality checks as file capture. The stable origin replaces the staging path.
func CaptureText(root, markdown, origin, project string) (Result, error) {
	f, err := os.CreateTemp("", "knowblazer-remember-*.md")
	if err != nil {
		return Result{}, err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(markdown); err != nil {
		_ = f.Close()
		return Result{}, err
	}
	if err := f.Close(); err != nil {
		return Result{}, err
	}
	return WithOptions(root, f.Name(), Options{AutoPromote: true, Origin: origin, Project: project})
}
