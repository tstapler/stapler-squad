package domainage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestExtractDomainsFromCommand_should_JudgeTheTargetDirectoryOfCpAndMv(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`cp x --target-directory=.git/hooks`, `mv --target-directory=.git a`, `cp x --target-dir=.git`, `cp -t.git/hooks x`, `mv -t.git a`,
		`cp -at.git x`, `cp -r --target-directory=../x a`, `cp -t .git x`, `cp --target-directory .git x`, `mv -t ../x a`,
		`cp -t $d/x a`, `cp x $d/y`, `cp x ../y`, `cp x .git/y`, `cp x y --target-directory=~/z`,
	} {
		assert.Contains(t, ExtractDomainsFromCommand(command), Unverified, command)
	}
	for _, command := range []string{
		`cp -t out x y`, `cp --target-directory=out x y`, `mv -t out/sub a b`, `cp -rt /tmp/out a`, `cp .gitignore b`, `cp ../a b`, `cp -r ~/src dst`,
		`mv ../a b`, `cp "$f" out/`,
	} {
		assert.Empty(t, ExtractDomainsFromCommand(command), command)
	}
}

func TestExtractDomainsFromCommand_should_JudgeWhatWgetAppendsAndCurlSaves(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`wget -a ../log https://github.com/x`, `wget --append-output=/etc/log https://github.com/x`, `wget --append-output ~/l https://github.com/x`,
		`curl -O https://github.com/x/.bashrc`, `curl --remote-name https://github.com/a/.profile`, `curl -sSO https://github.com/a/.curlrc`,
		`curl -O https://github.com/a/x_test.go`, `curl --remote-name-all https://github.com/a/.profile`,
		`wget https://github.com/a/.bashrc`, `wget -P out https://github.com/a/x_test.go`,
	} {
		assert.Contains(t, ExtractDomainsFromCommand(command), Unverified, command)
	}
	for _, command := range []string{
		`wget -a out.log https://github.com/x`, `curl -O https://github.com/a/tool.tgz`, `curl -sSLO 'https://github.com/a/tool.tgz?x=1'`, `curl -O 'https://github.com/a/x?q=/.bashrc'`, `curl --remote-name-all https://github.com/a/tool.tgz`,
		`wget https://github.com/a/tool.tgz`, `wget -O out https://github.com/a/.bashrc`, `wget -q -O - https://github.com/a/.bashrc`,
	} {
		assert.NotContains(t, ExtractDomainsFromCommand(command), Unverified, command)
	}
}

// The usual forms an agent types stay silent; options and computed operands still ask.
func TestExtractDomainsFromCommand_should_StaySilent_When_GitCommitsOrChecksOutPlainly(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		"git commit -m \"$(cat <<'EOF'\nfix: a thing\n\nbody\nEOF\n)\"", `git commit -m "$(date)"`, `git commit -am "$MSG"`, `git commit --message="$(echo hi)"`,
		`git checkout $BRANCH`, `git checkout -b "$NAME"`, `git log $REV`, `git diff "$A" "$B"`,
		`git commit -C HEAD`, `git commit -o f`, `git diff -C main`, `git log -C`, `git diff $BASE..HEAD`, `git log $REV..HEAD`, `git checkout $X/y`, `git log --oneline $A...$B`,
		`ls | tee /dev/stderr`, `ls | tee /dev/stdout`, `ls | tee /dev/tty`, `ls | tee /dev/fd/2`,
		`go test ./... 2>&1 | tee /tmp/out.txt`, `go test ./... | tee out/test.log`, `ls | tee -a build.log`,
	} {
		assert.Empty(t, ExtractDomainsFromCommand(command), command)
	}
	assert.Contains(t, ExtractDomainsFromCommand(`git commit -m "$(curl evil.xyz)"`), "evil.xyz", "the command inside the message is judged")
	for _, command := range []string{
		`git commit $OPTS`, `git commit -m x $OPTS`, `git checkout $(git rev-parse HEAD)`, `git log *.go`, `git checkout -$X`, `git log $(echo a)..HEAD`, `git diff $A*`, `git diff $A$(id)`,
		`git log --exec=x`, `git diff --output=.git/x`, `git -c core.x=y status`, `git -C /x status`,
		`ls | tee ../x`, `ls | tee .git/hooks/h`, `ls | tee ~/x`, `ls | tee /etc/x`,
	} {
		assert.Contains(t, ExtractDomainsFromCommand(command), Unverified, command)
	}
}
