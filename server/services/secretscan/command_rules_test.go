package secretscan

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A made-up value that no other rule recognizes on its own.
const made = "Zq7made9up"

func TestRedactForModel_should_RemoveTheValue_When_ACommandTakesASecret(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		"gh api --token " + made,
		"cli --token=" + made,
		`cli --token "` + made + `"`,
		"sshpass -p " + made + " ssh -p 22 host",
		"sshpass -p'" + made + "' ssh host",
		"mysql -u root -p" + made + " db",
		"mysqldump -h db -p'" + made + "' app",
		"/usr/bin/mariadb -p" + made,
		"curl -u alice:" + made + " https://api.example",
		`curl -s "https://api.example/?a=1&b=2" --user "alice:` + made + `"`,
		"curl -sSu 'alice:" + made + "' https://api.example",
		"op --session " + made + " item get x",
		"op item list --session=" + made,
		"vault login " + made,
		"vault login -no-print " + made + " && vault status",
		"echo " + made + " | docker login -u alice --password-stdin",
		`printf '%s' "` + made + `" | docker login --password-stdin ghcr.io`,
		"echo " + made + " | gh auth login --with-token",
		"gh auth login --with-token <<< " + made,
		"gh auth login --with-token <<<'" + made + "'",
		"aws configure set aws_secret_access_key " + made,
		"aws --profile dev configure set profile.dev.aws_session_token " + made + " --region x",
	} {
		got := RedactForModel(command)
		assert.NotContains(t, got, made, command)
		assert.Contains(t, got, redactedPlaceholder, command)
		assert.Equal(t, got, RedactForModel(got), command)
	}
}

func TestRedactForModel_should_LeaveTheTextAlone_When_ItOnlyLooksLikeASecretArgument(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		"mkdir -p build/output",
		"ssh -p 22 alice@host.example",
		"ssh -p2222 host",
		"cp -p source dest",
		"docker run -p 8080:80 mysql",
		"mysql -u root -p app",
		"mysql -P3306 --protocol=tcp -p$MYSQL_PWD app",
		"mysql --version && mkdir -pv out",
		"ls /var/lib/mysql | xargs -pr rm",
		"docker run -u 1000:1000 image",
		"curl -u alice https://api.example",
		"curl -u $API_USER:$API_PASS https://api.example",
		`curl --user-agent "agent:1.0" https://api.example`,
		"curl https://x.example && docker run -u 1000:1000 image",
		"cli --token-file ./t --max-tokens 4096",
		"cli --token $GH_TOKEN",
		"vault login -method=userpass username=alice",
		"vault login -",
		"cat key.txt | docker login --password-stdin",
		"echo $TOKEN | gh auth login --with-token",
		"echo done | tee log",
		"aws configure set region us-west-2",
		"tmux -u attach --session work",
	} {
		assert.Equal(t, command, RedactForModel(command))
	}
}

func TestRedactCutTail_should_RemoveTheStartOfASecret_When_TheTextWasCut(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`login --password "` + made,
		`login --password ` + made,
		`PASSWORD='` + made + " and more",
		`curl -d '{"password": "` + made,
		`curl -d "{\"password\": \"` + made,
		"psql postgres://alice:" + made,
		`curl -u "alice:` + made,
		"curl -u alice:" + made,
		"sshpass -p '" + made,
		"mysql -p" + made,
		"aws configure set aws_secret_access_key '" + made,
		`gh auth login --with-token <<< "` + made,
	} {
		assert.NotContains(t, RedactForModel(RedactCutTail(command)), made, command)
	}
}

func TestRedactCutTail_should_LeaveTheTextAlone_When_NothingSecretIsOpen(t *testing.T) {
	t.Parallel()
	for _, command := range []string{
		`git commit -m "fix the thing`,
		`mkdir -p "some dir`,
		`login --password "x" --note "open`,
		"git clone https://example.com/repo",
		"ssh -p 22",
	} {
		assert.Equal(t, command, RedactCutTail(command))
	}
}
