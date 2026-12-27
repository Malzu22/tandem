package bluetooth

import (
	"bytes"
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/Malzu22/tandem/iphone"
)

// These run on a Windows without Bluetooth, so they check that everything is
// called the right way up to the radio itself.

func TestLayouts(t *testing.T) {
	for name, x := range map[string][2]uintptr{
		"WSAQUERYSETW":                   {unsafe.Sizeof(querySet{}), 120},
		"BLUETOOTH_DEVICE_INFO":          {unsafe.Sizeof(deviceInfo{}), 560},
		"BLUETOOTH_DEVICE_SEARCH_PARAMS": {unsafe.Sizeof(deviceSearch{}), 40},
	} {
		if x[0] != x[1] {
			t.Errorf("%s is %d bytes, not %d", name, x[0], x[1])
		}
	}
	n := gattNS
	if got := typedEventHandler(n+"GattLocalCharacteristic", "aede376d-5412-4d74-92a8-8deb8526829c", n+"GattReadRequestedEventArgs", "93497243-f39c-484b-8ab6-996ba486cfa3"); *got != *guid("218a3e4a-aa9d-500e-bca7-047751bb10a3") {
		t.Errorf("%x", *got)
	}
}

func TestStringsAndBytes(t *testing.T) {
	start()
	for _, s := range []string{"", "a", "Mohammed's iPhone 📱", strings.Repeat("ع", 300)} {
		if got := takeString(newString(s)); got != s {
			t.Errorf("%q came back as %q", s, got)
		}
	}
	for _, n := range []int{1, 20, 5000} {
		b := bytes.Repeat([]byte{1, 2, 250}, n)
		buf, err := newBuffer(b)
		if err != nil {
			t.Fatal(err)
		}
		if got := readBuffer(buf); !bytes.Equal(got, b) {
			t.Errorf("%d bytes came back as %d", len(b), len(got))
		}
		buf.release()
	}
}

// Every class and interface must exist under the name used here.
func TestClasses(t *testing.T) {
	for class, iid := range map[string]string{
		"Windows.Devices.Bluetooth.BluetoothAdapter":        "8b02fb6a-ac4c-4741-8661-8eab7d17ea9f",
		"Windows.Devices.Bluetooth.BluetoothLEDevice":       "c8cf1a19-f0b6-4bf0-8689-41303de2d9f4",
		"Windows.Devices.Enumeration.DeviceInformation":     "c17f100e-3a46-4a78-8013-769dc9b97390",
		gattNS + "GattSession":                              "2e65b95c-539f-4db7-82a8-73bdbbf73ebf",
		gattNS + "GattServiceProvider":                      "31794063-5256-4054-a4f4-7bbe7755a57e",
		advNS + "BluetoothLEAdvertisementDataSection":       "e7a40942-a845-4045-bf7e-3e9971db8a6b",
		"Windows.Security.Cryptography.CryptographicBuffer": "320b7e22-3cb0-4cdf-8663-1d28910065eb",
	} {
		f, err := factory(class, iid)
		if err != nil {
			t.Errorf("%s: %v", class, err)
			continue
		}
		f.release()
	}
	for class, iid := range map[string]string{
		gattNS + "GattLocalCharacteristicParameters":        "faf73db4-4cff-44c7-8445-040e6ead0063",
		gattNS + "GattServiceProviderAdvertisingParameters": "e2ce31ab-6315-4c22-9bd7-781dbc3d8d82",
		advNS + "BluetoothLEAdvertisementPublisher":         "cde820f9-d9fa-43d6-a264-ddd8b7da8b78",
	} {
		f, err := activate(class, iid)
		if err != nil {
			t.Errorf("%s: %v", class, err)
			continue
		}
		f.release()
	}
}

// Windows calls back from its own threads.
func TestCallback(t *testing.T) {
	f, err := factory("Windows.System.Threading.ThreadPool", "b6bf67dd-84bd-44f8-ac1c-93ebcb9dba91")
	if err != nil {
		t.Fatal(err)
	}
	defer f.release()
	got := make(chan bool, 100)
	for i := 0; i < 100; i++ {
		h := newHandler(guid("1d1a8b8b-fa66-414f-9cbd-b65fc99d17fa"), func(*com) { got <- true })
		op, err := f.start(6, uintptr(unsafe.Pointer(h)))
		h.release()
		if err != nil {
			t.Fatal(err)
		}
		op.release()
	}
	for i := 0; i < 100; i++ {
		select {
		case <-got:
		case <-time.After(10 * time.Second):
			t.Fatalf("only %d of 100 calls came back", i)
		}
	}
	time.Sleep(200 * time.Millisecond)
	n := 0
	handlers.Range(func(any, any) bool { n++; return true })
	if n != 0 {
		t.Errorf("%d handlers were never let go", n)
	}
}

func TestWithoutRadio(t *testing.T) {
	r := New()
	le, err := lowEnergy()
	t.Logf("paired over LE: %v, %v", le, err)
	if err != nil {
		t.Error("looking for paired phones: ", err)
	}
	l, err := r.Phones()
	t.Logf("phones: %v, %v", l, err)
	if err == nil {
		t.Skip("this computer has Bluetooth")
	}
	if !errors.Is(err, iphone.ErrOff) {
		t.Errorf("no radio is told as %v", err)
	}
	if _, err := r.Dial(1, 0x1132); err == nil {
		t.Error("called a phone without a radio")
	} else {
		t.Logf("dial: %v", err)
	}
	if _, err := r.Serve(nil); err == nil {
		t.Error("served without a radio")
	} else {
		t.Logf("serve: %v", err)
	}
	r.Invite(true)
	r.Invite(false)
	// What Windows makes of the solicitation, without a radio to send it.
	i := &invitation{}
	t.Logf("offer: %v, ask: %v", i.offer(), i.ask())
	i.stop()
	if n := classicPhones(); len(n) != 0 {
		t.Error(n)
	}
	_ = syscall.Errno(0)
}
