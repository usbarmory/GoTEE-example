package main

import (
	"debug/elf"
	"encoding/binary"
	"fmt"
	"math/bits"
	"os"
)

const (
	regZero = 0
	regRA   = 1
	regT0   = 5
)

func encodeLUI(rd, imm20 uint32) uint32 {
	return (imm20 << 12) | (rd << 7) | 0x37
}

func encodeADDI(rd, rs1 uint32, imm12 int32) uint32 {
	return (uint32(imm12&0xfff) << 20) | (rs1 << 15) | (0x0 << 12) | (rd << 7) | 0x13
}

func encodeSLLI(rd, rs1, shamt uint32) uint32 {
	return ((shamt & 0x3f) << 20) | (rs1 << 15) | (0x1 << 12) | (rd << 7) | 0x13
}

func encodeJALR(rd, rs1 uint32, imm12 int32) uint32 {
	return (uint32(imm12&0xfff) << 20) | (rs1 << 15) | (0x0 << 12) | (rd << 7) | 0x67
}

func loadImm64(rd uint32, val uint64) []uint32 {
	lo := int64(int16(val<<4) >> 4) // signed 12-bit low part [-2048, 2047]
	hi := val - uint64(lo)

	if hi == 0 {
		return []uint32{encodeADDI(rd, regZero, int32(lo))}
	}

	if uint64(int64(int32(hi))) == hi {
		insns := []uint32{encodeLUI(rd, uint32(hi)>>12)}

		if lo != 0 {
			insns = append(insns, encodeADDI(rd, rd, int32(lo)))
		}

		return insns
	}

	shift := uint32(bits.TrailingZeros64(hi))
	insns := loadImm64(rd, hi>>shift)
	insns = append(insns, encodeSLLI(rd, rd, shift))

	if lo != 0 {
		insns = append(insns, encodeADDI(rd, rd, int32(lo)))
	}

	return insns
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: %s <elf-file>\n", os.Args[0])
		os.Exit(1)
	}

	f, err := elf.Open(os.Args[1])

	if err != nil {
		fmt.Fprintf(os.Stderr, "open elf %q: %v\n", os.Args[1], err)
		os.Exit(1)
	}
	defer f.Close()

	if f.Class != elf.ELFCLASS64 || f.Machine != elf.EM_RISCV {
		fmt.Fprintf(os.Stderr, "%q is not a 64-bit RISC-V ELF (class=%s, machine=%s)\n", os.Args[1], f.Class, f.Machine)
		os.Exit(1)
	}

	insns := loadImm64(regT0, f.Entry)
	insns = append(insns,
		encodeADDI(regRA, regT0, 0),   // mv ra, t0
		encodeJALR(regZero, regRA, 0), // ret
	)

	if err := binary.Write(os.Stdout, binary.LittleEndian, insns); err != nil {
		fmt.Fprintf(os.Stderr, "write failed: %v\n", err)
		os.Exit(1)
	}
}
