package utils

import "testing"

func TestParseRemoteIP(t *testing.T) {
	tests := []struct {
		remoteAddr   string
		want         string
		wantErr      bool
		wantLoopback bool
	}{
		{"127.0.0.1:1234", "127.0.0.1", false, true},
		{"192.168.1.5:1234", "192.168.1.5", false, false},
		{"[::1]:1234", "::1", false, true},
		{"[::1%lo]:1234", "::1", false, true},
		{"[::ffff:127.0.0.1]:1234", "127.0.0.1", false, true},
		{"[fe80::b47d:bcde:f54b:4289%Ethernet]:1234", "fe80::b47d:bcde:f54b:4289", false, false},
		{"[fe80::1%eth0]:1234", "fe80::1", false, false},
		{"127.0.0.1", "", true, false},
		{"notanip:1234", "", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.remoteAddr, func(t *testing.T) {
			got, err := ParseRemoteIP(tt.remoteAddr)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseRemoteIP() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got.String() != tt.want {
				t.Errorf("ParseRemoteIP() = %v, want %v", got, tt.want)
			}
			if got.IsLoopback() != tt.wantLoopback {
				t.Errorf("IsLoopback() = %v, want %v", got.IsLoopback(), tt.wantLoopback)
			}
		})
	}
}
