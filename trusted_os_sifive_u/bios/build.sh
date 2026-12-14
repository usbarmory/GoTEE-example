go run main.go  $* > bios.bin
exit 0

riscv64-linux-gnu-gcc -march=rv64g -mabi=lp64 -static -mcmodel=medany -fvisibility=hidden -nostdlib -nostartfiles -Tbios.ld bios.s -o bios.bin
