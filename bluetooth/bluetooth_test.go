package bluetooth

import (
	"encoding/hex"
	"testing"
)

func TestRecords(t *testing.T) {
	// Read by hand from the Bluetooth documents: MNS on channel 5.
	want := "3547" + "0900013503191133" + "0900043511" + "3503190100" + "35051900030805" + "3503190008" + "0900053503191002" +
		"090009" + "3508" + "3506191134090102" + "0901002507" + hex.EncodeToString([]byte("MAP MNS")) + "0903170a0000007f"
	if got := hex.EncodeToString(reports(5)); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if n := int(reader()[1]); n != len(reader())-2 || n > 255 {
		t.Error("the length is wrong")
	}
	if got := hex.EncodeToString(sockaddr(0xA1B2C3D4E5F6, 0x1132, 0)); got != "2000f6e5d4c3b2a10000321100000000001080"+"0000805f9b34fb00000000" {
		t.Error(got)
	}
	if got := addressOf("BluetoothLE#BluetoothLE00:1a:7d:da:71:13-a4:83:e7:11:22:33"); got != 0xa483e7112233 {
		t.Errorf("%x", got)
	}
}
