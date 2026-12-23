// Package version tells which code this binary was built from, so that people who use an installation
// can get its source, as the AGPL requires (ADR-05).
package version

const repository = "https://github.com/adrianofreires/core-mkt"

// The build of the image fills these in.
var (
	// Name is a release, such as v0.1.0, or the commit when there is no release.
	Name = "dev"
	// Commit is the full identifier of the commit.
	Commit = ""
)

// SourceURL returns the address of the source code of this exact version.
func SourceURL() string {
	if Commit == "" {
		return repository
	}

	return repository + "/tree/" + Commit
}
