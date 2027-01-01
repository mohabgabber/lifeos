package main

import (
	"bytes"
	_ "embed"
	"html"
	"os"
	"regexp"
	"strings"
)

//go:embed LICENSE
var lifeOSLicense string

//go:embed NOTICE
var lifeOSNotice string

// Set only on a verified public build. Never infer a repository from local Git remotes.
var publishedRepository string
var sourceRepoPattern = regexp.MustCompile(`^https://[a-zA-Z0-9][a-zA-Z0-9.-]*/[a-zA-Z0-9_-]+/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*$`)
var sourceCommitPattern = regexp.MustCompile(`^[a-f0-9]{40}$`)

func sourceTree(repo, commit string) string {
	repo = strings.TrimSuffix(repo, "/")
	if !sourceRepoPattern.MatchString(repo) || strings.HasSuffix(repo, ".git") || !sourceCommitPattern.MatchString(commit) {
		return ""
	}
	return repo + "/tree/" + commit
}

func withSourceNotice(page []byte) []byte {
	repo := publishedRepository
	if repo == "" {
		repo = os.Getenv("LIFEOS_SOURCE_REPOSITORY")
	}
	source := sourceTree(repo, revision)
	var section string
	if source != "" {
		section = `<a class="source-link" href="` + html.EscapeString(source) + `" rel="noreferrer noopener" target="_blank">Source for this version</a>`
	}
	section += `<details class="source-terms"><summary>License and credits</summary><pre>` + html.EscapeString(lifeOSNotice+"\n"+lifeOSLicense) + `</pre></details>`
	return bytes.Replace(page, []byte("<!-- lifeos-source -->"), []byte(section), 1)
}
