package main

import "lifeos/backend"

var revision = "local"
var publishedRepository string

func main() { backend.Run(revision, publishedRepository) }
