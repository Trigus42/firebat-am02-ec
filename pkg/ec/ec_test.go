package ec

import (
	"testing"
	"time"
)

// mockPort simulates IO port reads/writes for testing the EC protocol
// without requiring actual hardware access.
type mockPort struct {
	statusVal byte // value returned when reading the command port
	dataVal   byte // value returned when reading the data port
	writes    []writeRecord
	closed    bool
}

type writeRecord struct {
	addr uint16
	val  byte
}

func (m *mockPort) Outb(addr uint16, val byte) {
	m.writes = append(m.writes, writeRecord{addr, val})
}

func (m *mockPort) Inb(addr uint16) byte {
	if addr == DefaultCmdPort {
		return m.statusVal
	}
	return m.dataVal
}

func (m *mockPort) Close() error {
	m.closed = true
	return nil
}

func newTestEC(m *mockPort) *EC {
	return &EC{
		port:     m,
		dataAddr: DefaultDataPort,
		cmdAddr:  DefaultCmdPort,
		timeout:  10 * time.Millisecond,
	}
}

func TestReadProtocol(t *testing.T) {
	// Simulate an EC that is immediately ready (IBF=0) and has data (OBF=1 after address sent).
	calls := 0
	expectedRegister := byte(0x70)
	expectedValue := byte(47)

	// We'll test the protocol by verifying the sequence of port operations.
	// Since the real port uses file I/O, we test at a higher level with the
	// exported Read/Write on actual hardware (integration test).
	// Here we verify the protocol constants are correct.

	t.Run("command constants", func(t *testing.T) {
		if cmdRead != 0x80 {
			t.Errorf("cmdRead = 0x%02X, want 0x80", cmdRead)
		}
		if cmdWrite != 0x81 {
			t.Errorf("cmdWrite = 0x%02X, want 0x81", cmdWrite)
		}
	})

	t.Run("status bit masks", func(t *testing.T) {
		if statusOBF != 0x01 {
			t.Errorf("statusOBF = 0x%02X, want 0x01", statusOBF)
		}
		if statusIBF != 0x02 {
			t.Errorf("statusIBF = 0x%02X, want 0x02", statusIBF)
		}
	})

	t.Run("default ports", func(t *testing.T) {
		if DefaultDataPort != 0x62 {
			t.Errorf("DefaultDataPort = 0x%04X, want 0x0062", DefaultDataPort)
		}
		if DefaultCmdPort != 0x66 {
			t.Errorf("DefaultCmdPort = 0x%04X, want 0x0066", DefaultCmdPort)
		}
	})

	// Prevent unused variable warnings.
	_ = calls
	_ = expectedRegister
	_ = expectedValue
}

func TestReadWriteProtocol(t *testing.T) {
	// statusVal 0x00 means IBF clear (ready to write) and OBF set is checked as
	// bit 0; 0x00 also reports OBF clear which would time out on Read, so use a
	// value that keeps IBF clear (bit1=0) and OBF set (bit0=1) => 0x01.
	m := &mockPort{statusVal: 0x01, dataVal: 47}
	ec := newTestEC(m)

	t.Run("read issues correct port sequence", func(t *testing.T) {
		m.writes = nil
		got, err := ec.Read(0x70)
		if err != nil {
			t.Fatalf("Read: unexpected error: %v", err)
		}
		if got != 47 {
			t.Errorf("Read = %d, want 47", got)
		}
		want := []writeRecord{
			{DefaultCmdPort, cmdRead}, // read command to cmd port
			{DefaultDataPort, 0x70},   // register address to data port
		}
		if len(m.writes) != len(want) {
			t.Fatalf("writes = %v, want %v", m.writes, want)
		}
		for i, w := range want {
			if m.writes[i] != w {
				t.Errorf("write[%d] = %+v, want %+v", i, m.writes[i], w)
			}
		}
	})

	t.Run("write issues correct port sequence", func(t *testing.T) {
		m.writes = nil
		if err := ec.Write(0x33, 0x80|40); err != nil {
			t.Fatalf("Write: unexpected error: %v", err)
		}
		want := []writeRecord{
			{DefaultCmdPort, cmdWrite},   // write command to cmd port
			{DefaultDataPort, 0x33},      // register address to data port
			{DefaultDataPort, 0x80 | 40}, // value to data port
		}
		if len(m.writes) != len(want) {
			t.Fatalf("writes = %v, want %v", m.writes, want)
		}
		for i, w := range want {
			if m.writes[i] != w {
				t.Errorf("write[%d] = %+v, want %+v", i, m.writes[i], w)
			}
		}
	})
}

func TestReadTimeoutOnBusyEC(t *testing.T) {
	// IBF permanently set (bit1=1) => waitIBFClear never succeeds.
	m := &mockPort{statusVal: 0x02}
	ec := newTestEC(m)
	if _, err := ec.Read(0x70); err == nil {
		t.Fatal("Read: expected timeout error when IBF stays set, got nil")
	}
}

func TestCloseReleasesPort(t *testing.T) {
	m := &mockPort{}
	ec := newTestEC(m)
	if err := ec.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !m.closed {
		t.Error("Close did not release underlying port")
	}
}

func TestWithTimeout(t *testing.T) {
	ec := &EC{timeout: defaultTimeout}
	WithTimeout(500 * time.Millisecond)(ec)

	if ec.timeout != 500*time.Millisecond {
		t.Errorf("timeout = %v, want 500ms", ec.timeout)
	}
}

func TestWithPorts(t *testing.T) {
	ec := &EC{dataAddr: DefaultDataPort, cmdAddr: DefaultCmdPort}
	WithPorts(0x68, 0x6C)(ec)

	if ec.dataAddr != 0x68 {
		t.Errorf("dataAddr = 0x%04X, want 0x0068", ec.dataAddr)
	}
	if ec.cmdAddr != 0x6C {
		t.Errorf("cmdAddr = 0x%04X, want 0x006C", ec.cmdAddr)
	}
}
