package main

import (
	"context"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"runtime"
	"sync/atomic"
	"time"
)

const (
	ListenPort = ":9999"
	Socket1    = "/tmp/backend_1.sock"
	Socket2    = "/tmp/backend_2.sock"

	MaxIdleConns        = 200
	MaxIdleConnsPerHost = 100
	MaxConnsPerHost     = 200
	IdleConnTimeout     = 5 * time.Second
	DialTimeout         = 50 * time.Millisecond
	KeepAlive           = 60 * time.Second

	ReadTimeout  = 500 * time.Millisecond
	WriteTimeout = 500 * time.Millisecond
	IdleTimeout  = 5 * time.Second

	WriteBufferSize = 0
	ReadBufferSize  = 0

	ResponseHeaderTimeout = 200 * time.Millisecond
	TLSHandshakeTimeout   = 100 * time.Millisecond
)

type LoadBalancer struct {
	current uint64
	servers []*Server
}

func (lb *LoadBalancer) getNextServer() *Server {
	current := atomic.AddUint64(&lb.current, 1)
	return lb.servers[current&1]
}

type Server struct {
	Path      string
	Transport *http.Transport
	proxy     *httputil.ReverseProxy
}

func newServer(path string) *Server {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			d := &net.Dialer{
				Timeout:   DialTimeout,
				KeepAlive: KeepAlive,
			}
			return d.DialContext(ctx, "unix", path)
		},
		MaxIdleConns:          MaxIdleConns,
		MaxIdleConnsPerHost:   MaxIdleConnsPerHost,
		MaxConnsPerHost:       MaxConnsPerHost,
		IdleConnTimeout:       IdleConnTimeout,
		TLSHandshakeTimeout:   TLSHandshakeTimeout,
		ResponseHeaderTimeout: ResponseHeaderTimeout,

		DisableCompression: true,
		DisableKeepAlives:  false,
		WriteBufferSize:    WriteBufferSize,
		ReadBufferSize:     ReadBufferSize,

		ExpectContinueTimeout: 0,
		ForceAttemptHTTP2:     false,
	}

	u := &url.URL{Scheme: "http", Host: "unix"}
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.Transport = tr
	proxy.FlushInterval = -1

	return &Server{
		Path:      path,
		Transport: tr,
		proxy:     proxy,
	}
}

func main() {
	runtime.GOMAXPROCS(runtime.NumCPU())

	backendPaths := []string{Socket1, Socket2}

	lb := &LoadBalancer{
		servers: make([]*Server, 0, len(backendPaths)),
	}

	for _, path := range backendPaths {
		lb.servers = append(lb.servers, newServer(path))
	}

	server := &http.Server{
		Addr:           ListenPort,
		ReadTimeout:    ReadTimeout,
		WriteTimeout:   WriteTimeout,
		IdleTimeout:    IdleTimeout,
		MaxHeaderBytes: 4096,

		ReadHeaderTimeout: 100 * time.Millisecond,
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		selectedServer := lb.getNextServer()
		selectedServer.proxy.ServeHTTP(w, r)
	})

	server.Handler = mux

	log.Printf("load balancer starting on %s", ListenPort)
	for _, server := range lb.servers {
		go func(s *Server) {
			for i := 0; i < 5; i++ {
				req, _ := http.NewRequest("HEAD", "http://unix/", nil)
				ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
				s.Transport.RoundTrip(req.WithContext(ctx))
				cancel()
				time.Sleep(10 * time.Millisecond)
			}
		}(server)
	}

	if err := server.ListenAndServe(); err != nil {
		log.Fatal("Server failed to start:", err)
	}
}
