package main

import "testing"

func TestVLESSDisabled(t *testing.T) {
	cases := [][7]string{
		{"127.0.0.1:8445", "", "", "", "", "", ""},
		{"", "127.0.0.1:8445", "", "", "", "", ""},
		{"", "", "127.0.0.1:443", "", "", "", ""},
		{"", "", "", "synthetic.example.test", "", "", ""},
		{"", "", "", "", "0123456789abcdef", "", ""},
		{"", "", "", "", "", "/etc/avari-runtime/vless-key.bin", ""},
		{"", "", "", "", "", "", "127.0.0.1/32"},
	}
	for i, c := range cases {
		if err := checkVlessAvailability(c[0], c[1], c[2], c[3], c[4], c[5], c[6]); err == nil {
			t.Fatalf("case %d accepted disabled VLESS flags", i)
		}
	}
	if err := checkVlessAvailability("", "", "", "", "", "", ""); err != nil {
		t.Fatalf("empty VLESS flags rejected: %v", err)
	}
}
