package sshconn

import "testing"

func TestParseSSHConfigText(t *testing.T) {
	sample := `
# Global defaults
Host *
    ServerAliveInterval 60

Host bastion-prod
    HostName 10.20.0.2
    User jump
    Port 2222
    IdentityFile ~/.ssh/id_ed25519

Host api-staging-01
    HostName 10.20.8.11
    User deploy
    ProxyJump bastion-prod
`
	hosts := ParseSSHConfigText(sample)
	if len(hosts) != 2 {
		t.Fatalf("expected 2 hosts, got %d: %+v", len(hosts), hosts)
	}
	if hosts[0].Alias != "bastion-prod" || hosts[0].Port != 2222 {
		t.Fatalf("unexpected first host: %+v", hosts[0])
	}
	if hosts[1].ProxyJump != "bastion-prod" {
		t.Fatalf("expected ProxyJump bastion-prod, got %+v", hosts[1])
	}
}
