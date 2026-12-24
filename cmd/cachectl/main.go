package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

func main() {
	url := flag.String("url", "http://127.0.0.1:8080", "API URL")
	flag.Parse()
	args := flag.Args()
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: cachectl [-url URL] run workflow.json | runs | cache | cancel ID | health")
		os.Exit(2)
	}
	path := "/api/" + args[0]
	method := "GET"
	var body []byte
	var err error
	switch args[0] {
	case "run":
		if len(args) != 2 {
			os.Exit(2)
		}
		body, err = os.ReadFile(args[1])
		path = "/api/runs"
		method = "POST"
	case "cancel":
		if len(args) != 2 {
			os.Exit(2)
		}
		path = "/api/runs/" + args[1] + "/cancel"
		method = "POST"
	case "runs", "cache", "health":
	default:
		os.Exit(2)
	}
	if err != nil {
		panic(err)
	}
	req, _ := http.NewRequest(method, *url+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token := os.Getenv("CACHEMEIFYOUCAN_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var out bytes.Buffer
	if json.Indent(&out, data, "", "  ") == nil {
		fmt.Println(out.String())
	} else {
		fmt.Println(string(data))
	}
	if resp.StatusCode >= 400 {
		os.Exit(1)
	}
}
