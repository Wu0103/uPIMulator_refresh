package dram

import (
	"errors"
	"uPIMulator/src/encoding"
)

// MemoryOperation represents high–level DRAM operations that can be issued
// to the MRAM back–end. REFRESH is a maintenance operation whereas the
// others are demand requests created from DMA commands.
type MemoryOperation int

const (
	ACTIVATION MemoryOperation = iota
	READ
	WRITE
	PRECHARGE
	REFRESH
)

// MemoryCommand is the internal representation of a single DRAM operation
// after DMA commands have been decomposed (e.g., split by wordline).
// For normal READ/WRITE operations it carries address, size, payload and
// back–pointer to the originating DMA command.
//
// For REFRESH, address/size/byte_stream/dma_command are unused; instead
// we only track when this refresh was *supposed* to be scheduled so that
// the row buffer can later account how long the system was under refresh
// pressure (refresh_wait_cycles / refresh_impact_cycles).
type MemoryCommand struct {
	memory_operation MemoryOperation
	address          int64
	size             int64
	byte_stream      *encoding.ByteStream
	dma_command      *DmaCommand

	// scheduled_cycle is metadata attached to REFRESH commands; it records
	// the logical cycle when RefreshManager tried to schedule this refresh.
	// This is used purely for statistics and is ignored for other ops.
	scheduled_cycle     int64
	has_scheduled_cycle bool
}

func (this *MemoryCommand) InitActivation(memory_operation MemoryOperation, address int64) {
	this.memory_operation = memory_operation
	this.address = address
	this.size = 0
	this.byte_stream = nil
	this.dma_command = nil
	this.has_scheduled_cycle = false
}

func (this *MemoryCommand) InitRead(
	memory_operation MemoryOperation,
	address int64,
	size int64,
	dma_command *DmaCommand,
) {
	if memory_operation != READ {
		err := errors.New("memory operation != READ")
		panic(err)
	} else if dma_command.MemoryOperation() != READ {
		err := errors.New("DMA operation != READ")
		panic(err)
	}

	this.memory_operation = memory_operation
	this.address = address
	this.size = size

	this.byte_stream = new(encoding.ByteStream)
	this.byte_stream.Init()
	for i := int64(0); i < size; i++ {
		this.byte_stream.Append(0)
	}

	this.dma_command = dma_command
	this.has_scheduled_cycle = false
}

func (this *MemoryCommand) InitWrite(
	memory_operation MemoryOperation,
	address int64,
	size int64,
	byte_stream *encoding.ByteStream,
	dma_command *DmaCommand,
) {
	if memory_operation != WRITE {
		err := errors.New("memory operation != WRITE")
		panic(err)
	} else if dma_command.MemoryOperation() != WRITE {
		err := errors.New("DMA operation != WRITE")
		panic(err)
	} else if size != byte_stream.Size() {
		err := errors.New("size != byte stream's size")
		panic(err)
	}

	this.memory_operation = memory_operation
	this.address = address
	this.size = size
	this.byte_stream = byte_stream
	this.dma_command = dma_command
	this.has_scheduled_cycle = false
}

func (this *MemoryCommand) InitRefresh(memory_operation MemoryOperation) {
	if memory_operation != REFRESH {
		err := errors.New("memory operation != REFRESH")
		panic(err)
	}

	this.memory_operation = memory_operation
	this.address = 0
	this.size = 0
	this.byte_stream = nil
	this.dma_command = nil
	this.has_scheduled_cycle = false
}

func (this *MemoryCommand) MemoryOperation() MemoryOperation {
	return this.memory_operation
}

func (this *MemoryCommand) Address() int64 {
	return this.address
}

func (this *MemoryCommand) Size() int64 {
	return this.size
}

func (this *MemoryCommand) ByteStream() *encoding.ByteStream {
	if this.byte_stream == nil {
		err := errors.New("byte stream == nil")
		panic(err)
	}

	return this.byte_stream
}

func (this *MemoryCommand) SetByteStream(byte_stream *encoding.ByteStream) {
	if this.memory_operation != READ {
		err := errors.New("memory operation != READ")
		panic(err)
	}

	for i := int64(0); i < byte_stream.Size(); i++ {
		this.byte_stream.Set(int(i), byte_stream.Get(int(i)))
	}
}

func (this *MemoryCommand) DmaCommand() *DmaCommand {
	if this.dma_command == nil {
		err := errors.New("DMA command == nil")
		panic(err)
	}

	return this.dma_command
}

func (this *MemoryCommand) SetScheduledCycle(cycle int64) {
	this.scheduled_cycle = cycle
	this.has_scheduled_cycle = true
}

func (this *MemoryCommand) ScheduledCycle() int64 {
	if !this.has_scheduled_cycle {
		err := errors.New("memory command does not have scheduled cycle metadata")
		panic(err)
	}

	return this.scheduled_cycle
}

func (this *MemoryCommand) ClearScheduledCycle() {
	this.has_scheduled_cycle = false
}

func (this *MemoryCommand) HasScheduledCycle() bool {
	return this.has_scheduled_cycle
}
