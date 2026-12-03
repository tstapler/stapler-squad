package domainage

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Features that evaluate a variable's value as code ask.
func TestExtractDomainsFromCommand_should_Ask_When_AVariableIsEvaluatedAsCode(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`echo ${x@P}`, `echo ${x@E}`, `echo ${x@A}`, `echo ${x@a}`, `echo "${x@Q}"`,
		`echo ${x:$y}`, `echo ${x:1:$n}`, `echo ${a[$i]}`, `echo ${!x}`,
		`a[$x]=1`, `CI=1 a[$(id)]=1`, `[[ -v a[$x] ]]`, `[[ -R x ]]`, `printf -v a[$x] %s 1`, `test -v a[0]`, `[ -v x ]`,
	} {
		assert.Contains(t, ExtractDomainsFromCommand(command), Unverified, command)
	}
	for _, command := range []string{`echo ${x:1:2}`, `echo ${a[0]}`, `echo ${x:-d}`, `echo ${#x}`, `echo ${x/a/b}`, `a[1]=2`} {
		assert.NotContains(t, ExtractDomainsFromCommand(command), "evil.xyz", command)
	}
}

func TestExtractDomainsFromCommand_should_StaySilent_When_ADynamicTargetIsOneBareVariable(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`echo x > $OUT`, `echo x > ${LOG}`, `echo x > "$ERRS"`, `echo x >> $TMPDIR/x.log`, `ls 2> /dev/null`, `ls > out.txt 2>&1`,
		`echo x > /tmp/a.log`, `cp a b`, `mv a/b c/d`, `touch x y`, `mkdir -p out/sub`, `chmod +x run.sh`, `cd src/pkg && ls`, `cd .. && ls`,
		`cat <<EOF` + "\nhi\nEOF",
	} {
		assert.Empty(t, ExtractDomainsFromCommand(command), command)
	}
}

func TestExtractDomainsFromCommand_should_Ask_When_ATargetCouldLeaveTheWorkingTree(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`echo x > $a$b`, `echo x > ${a}${b}`, `echo x > /$d/log`, `echo x > $OUT/x`, `echo x > "$OUT"x`, `CI=1; echo x > $CI`,
		`d=dev; echo x > /$d/tcp/h/80`, `echo x > $HOME/.bashrc`, `echo x > ~/.bashrc`, `echo x > $TMPDIR/../x`, `echo x > $TMPDIR/.hid`,
		`echo x > ../x`, `echo x > /etc/x`, `echo x > /var/tmp/x`, `echo x > .bashrc`, `echo x > a/.config/x`, `echo x > .local/bin/tool`,
		`echo x > .zshrc`, `echo x > .profile`, `echo x > .gitconfig`, `echo x > .curlrc`, `echo x > .ssh/config`,
		`cp x ../y`, `cp x ~/y`, `cp x /usr/local/bin/y`, `mv x .git/hooks/h`, `touch ../x`, `mkdir ~/x`, `chmod +x /usr/bin/x`,
		`echo x > .g?t/hooks/h`, `echo x > .g*/hooks/h`, `echo x > .{g,}it/hooks/h`, `cp x [.]git/hooks/h`, `touch $h/x`,
		`cd .git`, `cd ../.hid`, `cd ~`, `cd .g*`,
		`export CI=1 d=dev; echo x > $d`, `echo x > $'\x2fdev/tcp/h/80'`,
	} {
		assert.Contains(t, ExtractDomainsFromCommand(command), Unverified, command)
	}
}

func TestExtractDomainsFromCommand_should_Ask_When_AnEnvironmentAssignmentIsNotOnTheShortList(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`FOO=1 ls`, `export FOO=1`, `env FOO=1 ls`, `X=1 go test ./...`, `PAGER=x git log`, `GIT_EXEC_PATH=x git status`, `NODE_OPTIONS=x ls`,
		`BASH_ENV=x ls`, `PYTHONPATH=x ls`, `GOFLAGS=-x go build ./...`, `HOME=/x ls`, `n=3`,
	} {
		assert.Contains(t, ExtractDomainsFromCommand(command), Unverified, command)
	}
	for _, command := range []string{
		`CI=1 go test ./...`, `NO_COLOR=1 ls`, `FORCE_COLOR=1 ls`, `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...`, `TZ=UTC date`,
		`LANG=C LC_ALL=C sort`, `DEBUG=1 ls`, `NODE_ENV=test ls`, `export CI=1`, `env CI=1 ls`,
	} {
		assert.NotContains(t, ExtractDomainsFromCommand(command), "evil.xyz", command)
	}
	assert.Empty(t, ExtractDomainsFromCommand(`CI=1 NO_COLOR=1 go test ./...`))
}

func TestExtractDomainsFromCommand_should_Ask_When_AGoOptionRunsOrWritesOutsideTheTree(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`go build -ldflags=-X=x ./...`, `go build -ldflags "-X x=y" ./...`, `go build -gcflags=all=-N ./...`, `go test -asmflags=x ./...`,
		`go build -gccgoflags=x ./...`, `go build -compiler gccgo ./...`, `go build -pkgconfig x ./...`,
		`go build -o ../x ./...`, `go build -o /usr/local/bin/x ./...`, `go test -coverprofile ~/c.out ./...`, `go test -cpuprofile=$HOME/p ./...`,
		`go test -memprofile /etc/p ./...`, `go test -trace .hidden/t ./...`, `go test -blockprofile=../b ./...`, `go test -mutexprofile=$x ./...`,
	} {
		assert.Contains(t, ExtractDomainsFromCommand(command), Unverified, command)
	}
	for _, command := range []string{
		`go build -o bin/x ./...`, `go build -o /dev/null ./...`, `go test -coverprofile=cover.out ./...`, `go test -cpuprofile /tmp/cpu.out ./...`, `go test -race -count=1 ./...`,
	} {
		assert.Empty(t, ExtractDomainsFromCommand(command), command)
	}
}

func TestExtractDomainsFromCommand_should_Ask_When_AClientWritesOutsideTheTree(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`curl -o ~/.bashrc https://github.com/x`, `curl -o../x https://github.com/x`, `curl --output=/etc/x https://github.com/x`,
		`curl -sSo ~/.curlrc https://github.com/x`, `curl --output-dir ~/bin -O https://github.com/x`, `curl -D .hid https://github.com/x`,
		`curl -c ../jar https://github.com/x`, `curl --dump-header /etc/h https://github.com/x`, `curl --cookie-jar=~/j https://github.com/x`,
		`wget -O ~/.bashrc https://github.com/x`, `wget -P ../x https://github.com/x`, `wget -o /etc/log https://github.com/x`,
		`wget --output-document=../x https://github.com/x`, `wget --directory-prefix ~/x https://github.com/x`,
		`scp host:f ~/.bashrc`, `scp f host:g ../x`, `rsync -a host:src ../dest`, `rsync -a host:src /etc/x`,
	} {
		assert.Contains(t, ExtractDomainsFromCommand(command), Unverified, command)
	}
	for _, command := range []string{
		`curl -sS -o out.json https://github.com/x`, `curl -o /tmp/x https://github.com/x`, `wget -q -O - https://github.com/x`,
		`scp box.evil.xyz:f ./f`, `rsync -a box.evil.xyz:src ./dest`,
	} {
		assert.NotContains(t, ExtractDomainsFromCommand(command), Unverified, command)
	}
}

func TestExtractDomainsFromCommand_should_StaySilent_When_OnlyPlainReadOnlyProgramsRun(t *testing.T) {
	t.Parallel()
	for _, command := range []string{`date`, `which go`, `whoami`, `diff a b`, `diff -u a b`, `basename /a/b.go`, `dirname /a/b.go`} {
		assert.Empty(t, ExtractDomainsFromCommand(command), command)
	}
}

// The bootstrap list is read once however many lookups need it at the same time.
func TestIsNewlyRegistered_should_ReadTheBootstrapOnce_When_LookupsRunTogether(t *testing.T) {
	t.Parallel()
	var bootstrapCalls atomic.Int32
	release := make(chan struct{})
	d := NewDomainAgeChecker(true)
	d.SetTransport(rdapFunc(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Host, "iana.org") {
			bootstrapCalls.Add(1)
			<-release
			return body(200, `{"services":[[["xyz"],["https://rdap.example/"]]]}`)
		}
		return status(404)
	}))
	done := make(chan struct{}, 6)
	for _, host := range []string{"a.ru", "b.ru", "c.ru", "d.ru", "e.ru", "f.ru"} {
		go func() { _, _ = d.IsNewlyRegistered(context.Background(), host); done <- struct{}{} }()
	}
	require.Eventually(t, func() bool { return bootstrapCalls.Load() >= 1 }, 5*time.Second, time.Millisecond)
	time.Sleep(30 * time.Millisecond) //nolint:notimesleeptest no hook shows the other lookups have reached the bootstrap
	close(release)
	for range 6 {
		<-done
	}
	assert.EqualValues(t, 1, bootstrapCalls.Load())
}

// A caller that gave up is not a failure of the list: the next lookup tries it again.
func TestIsNewlyRegistered_should_TryTheBootstrapAgain_When_TheFirstCallerGaveUp(t *testing.T) {
	t.Parallel()
	var bootstrapCalls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	d := NewDomainAgeChecker(true)
	d.SetTransport(rdapFunc(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Host, "iana.org") {
			if bootstrapCalls.Add(1) == 1 {
				cancel()
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			return body(200, `{"services":[[["xyz"],["https://rdap.example/"]]]}`)
		}
		return status(404)
	}))
	_, _ = d.IsNewlyRegistered(ctx, "first.ru")
	_, err := d.IsNewlyRegistered(context.Background(), "second.ru")
	require.Error(t, err)
	assert.EqualValues(t, 2, bootstrapCalls.Load(), "a cancelled read is not remembered as a failed one")
}
