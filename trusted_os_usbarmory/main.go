// Copyright (c) The GoTEE authors. All Rights Reserved.
//
// Use of this source code is governed by the license
// that can be found in the LICENSE file.

package main

import (
	_ "embed"
	"fmt"
	"log"
	"net"
	"os"
	"runtime"
	"time"
	_ "unsafe"

	"github.com/usbarmory/tamago/arm/tzc380"
	usbarmory "github.com/usbarmory/tamago/board/usbarmory/mk2"
	"github.com/usbarmory/tamago/dma"
	"github.com/usbarmory/tamago/soc/nxp/imx6ul"

	"github.com/usbarmory/go-net"
	"github.com/usbarmory/go-net/imx-usb"

	"github.com/usbarmory/GoTEE-example/internal/semihosting"
	"github.com/usbarmory/GoTEE-example/mem"
	"github.com/usbarmory/GoTEE-example/util"

	"github.com/usbarmory/GoTEE-example/internal/shell"
	_ "github.com/usbarmory/GoTEE-example/trusted_os_usbarmory/cmd"
	"github.com/usbarmory/GoTEE-example/trusted_os_usbarmory/internal"
)

const (
	sshPort = 22
	MAC     = "1a:55:89:a2:69:41"
	hostMAC = "1a:55:89:a2:69:42"
	CIDR    = "/24"
	IP      = "10.0.0.1"
	Gateway = "10.0.0.2"
)

// This example embeds the Trusted Applet and Main OS ELF binaries within the
// Trusted OS executable, using Go embed package.
//
// The loading strategy is up to implementers, on the NXP i.MX6 the armory-boot
// bootloader primitives can be used to create a bootable Trusted OS with
// authenticated disk loading of applets and kernels, see loadLinux() and:
//   https://pkg.go.dev/github.com/usbarmory/armory-boot

//go:embed assets/trusted_applet.elf
var taELF []byte

//go:embed assets/nonsecure_os_go.elf
var osELF []byte

//go:linkname ramStart runtime/goos.RamStart
var ramStart uint32 = mem.SecureStart

//go:linkname ramSize runtime/goos.RamSize
var ramSize uint32 = mem.SecureSize

func init() {
	log.SetFlags(log.Ltime)
	log.SetOutput(os.Stdout)

	mem.Init()

	imx6ul.CSU.Init()
	imx6ul.TZASC.Init()

	// Move DMA region to prevent NonSecure access, alternatively
	// iRAM/OCRAM (default DMA region) can be locked down on its own (as it
	// is outside TZASC control).
	dma.Init(mem.SecureDMAStart, mem.SecureDMASize)

	if imx6ul.Native {
		// redundant enforcement of Region 0 (entire memory space) defaults
		tzcAttr := (1 << tzc380.SP_SW_RD) | (1 << tzc380.SP_SW_WR)

		if err := imx6ul.TZASC.EnableRegion(0, 0, 0, tzcAttr); err != nil {
			panic("could not set TZASC defaults")
		}

		switch imx6ul.Family {
		case imx6ul.IMX6UL:
			imx6ul.SetARMFreq(imx6ul.Freq528)
			imx6ul.CAAM.DeriveKeyMemory = dma.Default()

			imx6ul.BEE.Init()
			defer imx6ul.BEE.Lock()

			if err := imx6ul.BEE.Enable(mem.AppletPhysicalStart, 0); err != nil {
				log.Fatalf("SM could not activate BEE, %v", err)
			}
		case imx6ul.IMX6ULL:
			imx6ul.SetARMFreq(imx6ul.FreqMax)
			imx6ul.DCP.Init()
			imx6ul.DCP.DeriveKeyMemory = dma.Default()
		}

		debugConsole, _ := usbarmory.DetectDebugAccessory(250 * time.Millisecond)
		<-debugConsole
	}

	shell.Banner = fmt.Sprintf("%s/%s (%s) • TEE security monitor (Secure World system/monitor)", runtime.GOOS, runtime.GOARCH, runtime.Version())

	gotee.TA = taELF
	gotee.OS = osELF
}

func serialConsole() {
	gotee.Console = util.NewScreenConsole()
	shell.SerialConsole(usbarmory.UART2)

	log.Printf("SM says goodbye")
	semihosting.Exit()
}

func main() {
	if !imx6ul.Native {
		serialConsole()
	}

	iface := gnet.Interface{}

	if err := iface.Init(IP+CIDR, MAC, Gateway); err != nil {
		log.Fatalf("SM could not initialize USB networking, %v", err)
	}

	iface.Stack.EnableICMP()

	// hook interface into Go runtime
	net.SocketFunc = iface.Stack.Socket

	ecm := &usbnet.ECM{
		Stack: iface.Stack,
	}

	ecm.HostMAC, _ = net.ParseMAC(hostMAC)
	ecm.DeviceMAC, _ = net.ParseMAC(MAC)

	if err := ecm.Init(); err != nil {
		return
	}

	listener, err := net.Listen("tcp4", fmt.Sprintf(":%d", sshPort))

	if err != nil {
		log.Fatalf("SM could not initialize SSH listener, %v", err)
	}

	gotee.Console = &util.Console{
		Handler:  shell.Handler,
		Listener: listener,
	}

	if err = gotee.Console.Start(); err != nil {
		log.Fatalf("SM could not initialize SSH server, %v", err)
	}

	usbarmory.USB1.Init()
	usbarmory.USB1.DeviceMode()
	usbarmory.USB1.Reset()

	// never returns
	usbarmory.USB1.Start(ecm.Device)
}
