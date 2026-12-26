package engine

import (
	"fmt"
	"net"
	"strings"
	"time"
)

// A phone that no longer finds the computer at its old address asks the whole
// network for it: "TANDEM? <id of the computer>". Only that computer answers.
// The phone still checks its certificate afterwards.
func (e *Engine) answerDiscovery(c net.PacketConn) {
	buf := make([]byte, 256)
	for {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			select {
			case <-e.closed:
				return
			default:
				time.Sleep(200 * time.Millisecond)
				continue
			}
		}
		if strings.TrimSpace(string(buf[:n])) == "TANDEM? "+e.cfg.PCID {
			_, _ = c.WriteTo([]byte(fmt.Sprintf("TANDEM! %s %d", e.cfg.PCID, e.opt.Port)), from)
		}
	}
}
