package hidpp

import (
	"errors"
	"fmt"
	"time"

	"github.com/txape10/leapedge/internal/hid"
)

const (
	// DefaultTimeout is how long one attempt waits for an answer.
	DefaultTimeout = 500 * time.Millisecond
	// DefaultRetries is how many extra attempts follow the first one.
	DefaultRetries = 2
)

var (
	// ErrTimeout means the device did not answer in time.
	ErrTimeout = errors.New("hidpp: no answer from the device")
	// ErrFeatureNotSupported means the device does not implement the feature.
	ErrFeatureNotSupported = errors.New("hidpp: feature not supported by the device")
	// ErrBadTransport means the transport broke its contract (see hid.Transport).
	ErrBadTransport = errors.New("hidpp: the transport returned an invalid length")
)

// DeviceError is an error report sent by the device.
type DeviceError struct{ Code byte }

// Error describes the error report, showing the code in hexadecimal.
func (e DeviceError) Error() string {
	return fmt.Sprintf("hidpp: the device reported error 0x%02X", e.Code)
}

// Conn talks HID++ 2.0 to one device through an open transport.
//
// It only reads from the device while it waits for an answer. Every report
// that is not that answer (including mouse movement and key reports) is
// dropped: it is never stored, logged or returned, it only passes through a
// short-lived buffer that is cleared when the call ends.
//
// A Conn is not safe for concurrent use: two simultaneous FeatureIndex calls
// would compete for the same answers. Use one Conn per goroutine, or add a lock.
//
// The zero value of Timeout means DefaultTimeout and a negative or zero Retries
// means no extra attempts. T must not be nil.
type Conn struct {
	T       hid.Transport
	Dev     byte
	Timeout time.Duration
	Retries int

	now func() time.Time // replaced by tests; nil means time.Now
}

// NewConn returns a Conn with the default timeout and retries.
func NewConn(t hid.Transport, device byte) *Conn {
	return &Conn{T: t, Dev: device, Timeout: DefaultTimeout, Retries: DefaultRetries}
}

// FeatureIndex asks the device at which index it implements featureID.
// It returns ErrFeatureNotSupported if it does not, a DeviceError if the
// device answers with an error, and ErrTimeout after all attempts.
func (c *Conn) FeatureIndex(featureID uint16) (byte, error) {
	request := BuildGetFeature(c.Dev, featureID)
	for attempt := 0; attempt <= max(c.Retries, 0); attempt++ {
		if err := c.T.Write(request); err != nil {
			return 0, fmt.Errorf("sending the feature request: %w", err)
		}
		index, err := c.awaitFeature()
		if errors.Is(err, ErrTimeout) {
			continue
		}
		return index, err
	}
	return 0, ErrTimeout
}

func (c *Conn) awaitFeature() (byte, error) {
	now := c.now
	if now == nil {
		now = time.Now
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	deadline := now().Add(timeout)
	buf := make([]byte, 64)
	defer clear(buf)
	for {
		remaining := deadline.Sub(now())
		if remaining <= 0 {
			return 0, ErrTimeout
		}
		n, err := c.T.Read(buf, remaining)
		if err != nil {
			return 0, fmt.Errorf("reading the feature answer: %w", err)
		}
		if n < 0 || n > len(buf) {
			return 0, fmt.Errorf("%w (%d)", ErrBadTransport, n)
		}
		if n == 0 {
			return 0, ErrTimeout
		}
		r := Parse(buf[:n])
		if r.Kind == KindIgnored || r.Device != c.Dev ||
			r.SoftwareID != SoftwareIDFeature || r.Function != functionGetFeature ||
			r.FeatureIndex != rootFeatureIndex {
			continue
		}
		if r.Kind == KindError {
			return 0, DeviceError{Code: r.ErrorCode}
		}
		if r.Payload[0] == 0 {
			return 0, ErrFeatureNotSupported
		}
		return r.Payload[0], nil
	}
}

// SetCurrentHost switches the device to the zero-based Easy-Switch channel
// host (0 to MaxHost). featureIndex is the index returned by
// FeatureIndex(FeatureChangeHost). The device does not answer, so success only
// means the report was written.
func (c *Conn) SetCurrentHost(featureIndex, host byte) error {
	msg, err := BuildSetCurrentHost(c.Dev, featureIndex, host)
	if err != nil {
		return err
	}
	if err := c.T.Write(msg); err != nil {
		return fmt.Errorf("sending SetCurrentHost: %w", err)
	}
	return nil
}
