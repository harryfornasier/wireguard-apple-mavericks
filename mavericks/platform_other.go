// SPDX-License-Identifier: MIT

//go:build !darwin

package main

import (
	"context"
	"errors"
	"net"

	"golang.zx2c4.com/wireguard/tun"
)

// Only so that the tests run on other systems.

func openTun(int) (tun.Device, error) { return nil, errors.New("only OS X is supported") }

func watchNetwork(context.Context) <-chan struct{} { return make(chan struct{}) }

func peerUID(*net.UnixConn) (uint32, error) { return 0, errors.New("only OS X is supported") }
