package netxtest

import (
	"bufio"
	"net"
	"strings"
	"time"
)

// StartSMTP starts a small mail server on a free local port: it greets,
// answers EHLO (without STARTTLS), takes MAIL, refuses every recipient
// with 550, and answers RSET and QUIT. It returns its address and the
// function that stops it.
func StartSMTP() (string, func(), error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go smtpSession(c)
		}
	}()
	return l.Addr().String(), func() { l.Close() }, nil
}

func smtpSession(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(30 * time.Second))
	say := func(s string) { _, _ = c.Write([]byte(s + "\r\n")) }
	say("220 mail.test ESMTP")
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		switch strings.ToUpper(strings.Fields(line + " x")[0]) {
		case "EHLO":
			say("250-mail.test hello")
			say("250 SIZE 10240000")
		case "MAIL", "RSET":
			say("250 ok")
		case "RCPT":
			say("550 relay not permitted")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("500 not here")
		}
	}
}
