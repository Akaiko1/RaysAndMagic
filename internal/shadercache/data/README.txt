Generated shader artifacts belong here, not in Git.
Run go run ./tools/shadergen from the repository root. It compiles only the
shaders whose source, compile command or compiler changed. Deleting
shaders.json.gz compiles them all again, but only for the compilers of this
computer: binaries brought from another one are lost.
Without artifacts, Ebitengine compiles shaders at runtime.
