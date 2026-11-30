package enrich

import (
	"testing"
	"testing/fstest"
)

func TestReadSSHPolicy(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		keyOnly bool
		wantErr bool
	}{
		{name: "defaults allow passwords", files: map[string]string{SSHDConfig: "Port 22\n"}},
		{
			name:    "both off",
			files:   map[string]string{SSHDConfig: "PasswordAuthentication no\nKbdInteractiveAuthentication no\n"},
			keyOnly: true,
		},
		{
			name:    "legacy challenge response and equals sign",
			files:   map[string]string{SSHDConfig: "passwordauthentication=no\nChallengeResponseAuthentication = no\n"},
			keyOnly: true,
		},
		{
			name:  "only password off",
			files: map[string]string{SSHDConfig: "PasswordAuthentication no\n"},
		},
		{
			name: "first value wins over a later one",
			files: map[string]string{SSHDConfig: "PasswordAuthentication yes\nPasswordAuthentication no\n" +
				"KbdInteractiveAuthentication no\n"},
		},
		{
			name: "include before main value wins",
			files: map[string]string{
				SSHDConfig:                        "Include /etc/ssh/sshd_config.d/*.conf\nPasswordAuthentication yes\n",
				"etc/ssh/sshd_config.d/50-a.conf": "PasswordAuthentication no\n",
				"etc/ssh/sshd_config.d/60-b.conf": "KbdInteractiveAuthentication no\n",
			},
			keyOnly: true,
		},
		{
			name: "relative include resolves against etc ssh",
			files: map[string]string{
				SSHDConfig:               "Include hardening.conf\n",
				"etc/ssh/hardening.conf": "PasswordAuthentication no\nKbdInteractiveAuthentication no\n",
			},
			keyOnly: true,
		},
		{
			name: "cloud image override enables passwords",
			files: map[string]string{
				SSHDConfig: "Include /etc/ssh/sshd_config.d/*.conf\nPasswordAuthentication no\nKbdInteractiveAuthentication no\n",
				"etc/ssh/sshd_config.d/50-cloud-init.conf": "PasswordAuthentication yes\n",
			},
		},
		{
			name: "match block enabling passwords is not key only",
			files: map[string]string{SSHDConfig: "PasswordAuthentication no\nKbdInteractiveAuthentication no\n" +
				"Match Address 10.0.0.0/8\n  PasswordAuthentication yes\n"},
		},
		{
			name: "match block disabling passwords does not count globally",
			files: map[string]string{SSHDConfig: "KbdInteractiveAuthentication no\n" +
				"Match User deploy\n  PasswordAuthentication no\n"},
		},
		{
			name: "match all returns to global scope",
			files: map[string]string{SSHDConfig: "Match User deploy\n  X11Forwarding no\nMatch all\n" +
				"PasswordAuthentication no\nKbdInteractiveAuthentication no\n"},
			keyOnly: true,
		},
		{
			name: "match all enabling passwords overrides an earlier global no",
			files: map[string]string{SSHDConfig: "PasswordAuthentication no\nKbdInteractiveAuthentication no\n" +
				"Match all\nPasswordAuthentication yes\n"},
		},
		{
			name: "include inside match is conditional",
			files: map[string]string{
				SSHDConfig:         "PasswordAuthentication no\nKbdInteractiveAuthentication no\nMatch User ops\n  Include ops.conf\n",
				"etc/ssh/ops.conf": "PasswordAuthentication yes\n",
			},
		},
		{
			name:    "quoted values and comments",
			files:   map[string]string{SSHDConfig: "# PasswordAuthentication yes\nPasswordAuthentication \"no\" # off\nKbdInteractiveAuthentication no\n"},
			keyOnly: true,
		},
		{
			name: "include loop is refused",
			files: map[string]string{
				SSHDConfig:          "Include loop.conf\n",
				"etc/ssh/loop.conf": "Include loop.conf\n",
			},
			wantErr: true,
		},
		{name: "missing config", files: map[string]string{}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := fstest.MapFS{}
			for name, body := range tt.files {
				fsys[name] = &fstest.MapFile{Data: []byte(body)}
			}
			got, err := ReadSSHPolicy(fsys)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got.KeyOnly() != tt.keyOnly {
				t.Fatalf("KeyOnly() = %v (%+v), want %v", got.KeyOnly(), got, tt.keyOnly)
			}
		})
	}
}

func FuzzReadSSHPolicy(f *testing.F) {
	f.Add("PasswordAuthentication no\nKbdInteractiveAuthentication no\n")
	f.Add("Match User x\nPasswordAuthentication \"yes\nInclude *.conf\n")
	f.Add("=\n\"\"\n#\nInclude\n")
	f.Fuzz(func(t *testing.T, body string) {
		fsys := fstest.MapFS{
			SSHDConfig:       {Data: []byte(body)},
			"etc/ssh/x.conf": {Data: []byte(body)},
		}
		p, err := ReadSSHPolicy(fsys)
		if err == nil && p.KeyOnly() && (p.Password || p.KeyboardInteractive) {
			t.Fatalf("inconsistent policy %+v", p)
		}
	})
}
