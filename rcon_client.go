package main

import (
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/gorcon/rcon"
)

type ClientState int

const (
	StateDisconnected ClientState = iota
	StateConnecting
	StateConnected
	StateError
)

func (s ClientState) String() string {
	switch s {
	case StateDisconnected:
		return "Disconnected"
	case StateConnecting:
		return "Connecting..."
	case StateConnected:
		return "Connected"
	case StateError:
		return "Error"
	default:
		return "Unknown"
	}
}

type RconClient struct {
	profile          ServerProfile
	conn             *rcon.Conn
	mu               sync.Mutex
	state            ClientState
	lastErr          error
	latency          time.Duration
	active           bool
	version          string
	keepAliveRunning bool
}

func (c *RconClient) SetVersion(v string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.version = v
}

func (c *RconClient) Version() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.version != "" {
		return c.version
	}
	if c.profile.GameType == "minecraft" {
		return "Minecraft Server"
	}
	return "Source Server"
}

func NewRconClient(profile ServerProfile) *RconClient {
	return &RconClient{
		profile: profile,
		state:   StateDisconnected,
	}
}

func (c *RconClient) Address() string {
	return net.JoinHostPort(c.profile.Host, c.profile.Port)
}

func (c *RconClient) Connect() error {
	c.mu.Lock()
	c.state = StateConnecting
	c.lastErr = nil
	c.mu.Unlock()

	addr := c.Address()
	
	// Set a connection timeout
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.Dial("tcp", addr)
	if err != nil {
		c.mu.Lock()
		c.state = StateError
		c.lastErr = err
		c.mu.Unlock()
		return err
	}
	conn.Close() // Close this temp connection and use rcon.Dial

	// Now Dial using rcon package
	start := time.Now()
	rconConn, err := rcon.Dial(addr, c.profile.Password)
	if err != nil {
		c.mu.Lock()
		c.state = StateError
		c.lastErr = err
		c.mu.Unlock()
		return err
	}

	c.mu.Lock()
	c.conn = rconConn
	c.state = StateConnected
	c.latency = time.Since(start)
	c.active = true
	if !c.keepAliveRunning {
		c.keepAliveRunning = true
		go c.keepAliveLoop()
	}
	c.mu.Unlock()

	return nil
}

func (c *RconClient) ping() (time.Duration, error) {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()

	if conn == nil {
		return 0, fmt.Errorf("no connection")
	}

	start := time.Now()
	pingCmd := "ping"
	if c.profile.GameType == "source" {
		pingCmd = "status"
	}

	type pingResult struct {
		err error
	}
	ch := make(chan pingResult, 1)
	go func() {
		_, err := conn.Execute(pingCmd)
		ch <- pingResult{err: err}
	}()

	select {
	case res := <-ch:
		if res.err != nil {
			return 0, res.err
		}
		return time.Since(start), nil
	case <-time.After(5 * time.Second):
		return 0, fmt.Errorf("ping timeout")
	}
}

func (c *RconClient) keepAliveLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		<-ticker.C

		c.mu.Lock()
		active := c.active
		state := c.state
		c.mu.Unlock()

		if !active {
			c.mu.Lock()
			c.keepAliveRunning = false
			c.mu.Unlock()
			return
		}

		if state == StateConnected {
			lat, err := c.ping()
			if err != nil {
				c.mu.Lock()
				if c.conn != nil {
					c.conn.Close()
					c.conn = nil
				}
				c.state = StateConnecting
				c.mu.Unlock()

				_ = c.Connect()
			} else {
				c.mu.Lock()
				c.latency = lat
				c.mu.Unlock()
			}
		} else if state == StateError {
			_ = c.Connect()
		}
	}
}

func (c *RconClient) Disconnect() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.conn != nil {
		c.conn.Close()
		c.conn = nil
	}
	c.state = StateDisconnected
	c.active = false
	c.latency = 0
}

func (c *RconClient) State() ClientState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *RconClient) Latency() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.latency
}

func (c *RconClient) LastError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastErr
}

func (c *RconClient) Execute(command string) (string, time.Duration, error) {
	c.mu.Lock()
	state := c.state
	conn := c.conn
	c.mu.Unlock()

	if state != StateConnected || conn == nil {
		// Try to reconnect
		err := c.Connect()
		if err != nil {
			return "", 0, fmt.Errorf("client not connected and reconnect failed: %w", err)
		}
		
		c.mu.Lock()
		conn = c.conn
		c.mu.Unlock()
	}

	start := time.Now()
	
	// Create a channel to run the RCON command with a timeout
	type result struct {
		output string
		err    error
	}
	resChan := make(chan result, 1)

	go func() {
		output, err := conn.Execute(command)
		resChan <- result{output: output, err: err}
	}()

	var res result
	select {
	case res = <-resChan:
		// Done
	case <-time.After(8 * time.Second):
		// Command timeout
		c.mu.Lock()
		c.state = StateError
		c.lastErr = fmt.Errorf("command timed out")
		if c.conn != nil {
			c.conn.Close()
			c.conn = nil
		}
		c.mu.Unlock()
		return "", 0, fmt.Errorf("command execution timed out")
	}

	elapsed := time.Since(start)

	if res.err != nil {
		// Reconnect and retry once (connection might have been closed by server due to inactivity)
		c.mu.Lock()
		if c.conn != nil {
			c.conn.Close()
			c.conn = nil
		}
		c.state = StateConnecting
		c.mu.Unlock()

		err := c.Connect()
		if err != nil {
			c.mu.Lock()
			c.state = StateError
			c.lastErr = fmt.Errorf("command execution failed and reconnection failed: %w", res.err)
			c.mu.Unlock()
			return "", 0, fmt.Errorf("execution failed and reconnection failed: %w", res.err)
		}

		c.mu.Lock()
		conn = c.conn
		c.mu.Unlock()

		startRetry := time.Now()
		retryResChan := make(chan result, 1)
		go func() {
			output, err := conn.Execute(command)
			retryResChan <- result{output: output, err: err}
		}()

		select {
		case res = <-retryResChan:
			elapsed = time.Since(startRetry)
		case <-time.After(8 * time.Second):
			c.mu.Lock()
			c.state = StateError
			c.lastErr = fmt.Errorf("retry command timed out")
			if c.conn != nil {
				c.conn.Close()
				c.conn = nil
			}
			c.mu.Unlock()
			return "", 0, fmt.Errorf("retry command execution timed out")
		}

		if res.err != nil {
			c.mu.Lock()
			c.state = StateError
			c.lastErr = res.err
			c.mu.Unlock()
			return "", 0, res.err
		}
	}

	c.mu.Lock()
	c.latency = elapsed
	c.state = StateConnected
	c.mu.Unlock()

	return res.output, elapsed, nil
}
