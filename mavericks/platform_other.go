// SPDX-License-Identifier: MIT

//go:build !darwin

package main

import (
	"context"
	"errors"

	"golang.zx2c4.com/wireguard/tun"
)

// Only so that the tests run on other systems.

func openTun(int) (tun.Device, error) { return nil, errors.New("only OS X is supported") }

func watchNetwork(context.Context) <-chan struct{} { return make(chan struct{}) }
