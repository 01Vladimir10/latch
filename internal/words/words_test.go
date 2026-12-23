package words

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func TestList(t *testing.T) {
	// The checksum of the list published with BIP-39.
	if got := hex.EncodeToString(func() []byte { s := sha256.Sum256([]byte(english)); return s[:] }()); got != "2f5eed53a4727b4bf8880d8f3f199efc90e58503646d9ff8eff3a2ed3b24dbda" {
		t.Fatalf("the word list was changed: %s", got)
	}
	seen := map[string]bool{}
	for i, w := range list {
		if i > 0 && list[i-1] >= w {
			t.Fatalf("%s is out of order", w)
		}
		if p := w[:min(4, len(w))]; seen[p] {
			t.Fatalf("%s is ambiguous", p)
		} else {
			seen[p] = true
		}
	}
	if len(list) != 2048 {
		t.Fatalf("%d words", len(list))
	}
}

// Reference vectors: https://github.com/trezor/python-mnemonic/blob/master/vectors.json
var vectors = map[string]string{
	strings.Repeat("00", 32): strings.Repeat("abandon ", 23) + "art",
	strings.Repeat("7f", 32): "legal winner thank year wave sausage worth useful legal winner thank year wave sausage worth useful legal winner thank year wave sausage worth title",
	strings.Repeat("80", 32): "letter advice cage absurd amount doctor acoustic avoid letter advice cage absurd amount doctor acoustic avoid letter advice cage absurd amount doctor acoustic bless",
	strings.Repeat("ff", 32): strings.Repeat("zoo ", 23) + "vote",
	"68a79eaca2324873eacc50cb9c6eca8cc68ea5d936f98787c60c7ebc74e6ce7c": "hamster diagram private dutch cause delay private meat slide toddler razor book happy fancy gospel tennis maple dilemma loan word shrug inflict delay length",
	"9f6a2878b2520799a44ef18bc7df394e7061a224d2c33cd015b157d746869863": "panda eyebrow bullet gorilla call smoke muffin taste mesh discover soft ostrich alcohol speed nation flash devote level hobby quick inner drive ghost inside",
	"066dca1a2bb7e8a1db2832148ce9933eea0f3ac9548d793112d9a95c9407efad": "all hour make first leader extend hole alien behind guard gospel lava path output census museum junior mass reopen famous sing advance salt reform",
	"f585c11aec520db57dd353c69554b21a89b20fb0650966fa0a9d6f74fd989d8f": "void come effort suffer camp survey warrior heavy shoot primary clutch crush open amazing screen patrol group space point ten exist slush involve unfold",
}

func TestVectors(t *testing.T) {
	for h, want := range vectors {
		key, _ := hex.DecodeString(h)
		got, err := Encode(key)
		if err != nil || strings.Join(got, " ") != want {
			t.Errorf("%s: %v %v", h, got, err)
		}
		if back, err := Decode(want); err != nil || !bytes.Equal(back, key) {
			t.Errorf("%s: %x %v", want, back, err)
		}
	}
}

func TestForgivingInput(t *testing.T) {
	key := make([]byte, KeyLen)
	rand.Read(key)
	ws, _ := Encode(key)
	var typed strings.Builder
	for i, w := range ws {
		typed.WriteString(strings.ToUpper(w[:min(4, len(w))]))
		typed.WriteString([]string{"\n", "  ", ", ", "\r\n12. ", "\u00a0"}[i%5])
	}
	if got, err := Decode(typed.String()); err != nil || !bytes.Equal(got, key) {
		t.Fatalf("%q: %v", typed.String(), err)
	}
}

func TestMistakes(t *testing.T) {
	good := strings.Fields(vectors["68a79eaca2324873eacc50cb9c6eca8cc68ea5d936f98787c60c7ebc74e6ce7c"])
	try := func(ws []string) error { _, err := Decode(strings.Join(ws, " ")); return err }
	if err := try(good[:23]); err == nil || !strings.Contains(err.Error(), "this has 23") {
		t.Error(err)
	}
	typo := append([]string(nil), good...)
	typo[4] = "cuase"
	if err := try(typo); err == nil || !strings.Contains(err.Error(), "word 5") {
		t.Error(err)
	}
	swapped := append([]string(nil), good...)
	swapped[0], swapped[1] = swapped[1], swapped[0]
	if err := try(swapped); !errors.Is(err, ErrChecksum) {
		t.Error(err)
	}
	if _, err := Encode(make([]byte, 16)); err == nil {
		t.Error("a short key was accepted")
	}
}

func FuzzDecode(f *testing.F) {
	for _, v := range vectors {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, s string) {
		key, err := Decode(s)
		if err != nil {
			return
		}
		ws, err := Encode(key)
		if err != nil {
			t.Fatal(err)
		}
		if again, err := Decode(strings.Join(ws, " ")); err != nil || !bytes.Equal(again, key) {
			t.Fatal("not reversible")
		}
	})
}
