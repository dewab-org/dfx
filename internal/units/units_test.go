package units

import "testing"

func TestFormatIEC(t *testing.T) {
	f := Formatter{Mode: IEC}
	tests := []struct {
		n    uint64
		want string
	}{
		{0, "0B"},
		{1, "1B"},
		{1023, "1023B"},
		{1024, "1Ki"},
		{24576, "24Ki"},
		// The measured machine: 460Gi size, 38Gi avail, 13Gi used.
		{494384795648, "460Gi"},
		{40298840064, "38Gi"},
		{13762363392, "13Gi"},
		// Four or fewer significant digits, as df documents.
		{1649267441664, "1.5Ti"},
		{4000787030016, "3.6Ti"},
		{4 << 30, "4Gi"},
	}
	for _, tt := range tests {
		if got := f.Format(tt.n); got != tt.want {
			t.Errorf("IEC Format(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestFormatSI(t *testing.T) {
	f := Formatter{Mode: SI}
	tests := []struct {
		n    uint64
		want string
	}{
		{0, "0B"},
		{999, "999B"},
		{1000, "1k"},
		{494384795648, "494G"},
		{12000000000000, "12T"},
	}
	for _, tt := range tests {
		if got := f.Format(tt.n); got != tt.want {
			t.Errorf("SI Format(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestFormatBlocks(t *testing.T) {
	// -P uses 512-byte blocks on BSD; -k forces 1024.
	tests := []struct {
		n    uint64
		size uint64
		want string
	}{
		{494384795648, BlockPOSIX, "965595304"},
		{494384795648, BlockK, "482797652"},
		{494384795648, BlockM, "471483"},
		{494384795648, BlockG, "461"},
		// A partially used block counts as used, as df does.
		{1, BlockPOSIX, "1"},
		{513, BlockPOSIX, "2"},
		{0, BlockPOSIX, "0"},
		// Zero block size falls back to 1024 rather than dividing by zero.
		{1024, 0, "1"},
	}
	for _, tt := range tests {
		f := Formatter{Mode: Blocks, BlockSize: tt.size}
		if got := f.Format(tt.n); got != tt.want {
			t.Errorf("Blocks(%d) Format(%d) = %q, want %q", tt.size, tt.n, got, tt.want)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	f := Formatter{Mode: Bytes}
	if got := f.Format(494384795648); got != "494384795648" {
		t.Errorf("Bytes Format = %q", got)
	}
}

func TestPercent(t *testing.T) {
	tests := []struct {
		frac  float64
		known bool
		want  string
	}{
		{0.255, true, "26%"},
		{0.918, true, "92%"},
		{0, true, "0%"},
		{1, true, "100%"},
		// APFS and network filesystems often report no inodes; "-" is what df
		// prints, and it beats a confident 0%.
		{0, false, "-"},
	}
	for _, tt := range tests {
		if got := Percent(tt.frac, tt.known); got != tt.want {
			t.Errorf("Percent(%v, %v) = %q, want %q", tt.frac, tt.known, got, tt.want)
		}
	}
}

func TestCount(t *testing.T) {
	if got := Count(487000, true); got != "487000" {
		t.Errorf("Count = %q", got)
	}
	if got := Count(0, false); got != "-" {
		t.Errorf("Count unknown = %q, want %q", got, "-")
	}
}
