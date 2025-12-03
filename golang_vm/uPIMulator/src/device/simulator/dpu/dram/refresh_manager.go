package dram

import (
	"errors"
	"fmt"
	"uPIMulator/src/misc"
)

// RefreshManager periodically injects refresh commands into the memory controller.
// The manager itself is lightweight; all heavy lifting is handled by the controller
// and the row buffer, but having a dedicated component keeps the refresh cadence
// logic centralized and testable.
type RefreshManager struct {
	channel_id int
	rank_id    int
	dpu_id     int

	t_refresh int64

	cycles             int64
	next_refresh_cycle int64

	memory_controller *MemoryController

	stat_factory *misc.StatFactory
}

func (this *RefreshManager) Init(
	channel_id int,
	rank_id int,
	dpu_id int,
	command_line_parser *misc.CommandLineParser,
) {
	if channel_id < 0 {
		err := errors.New("channel ID < 0")
		panic(err)
	} else if rank_id < 0 {
		err := errors.New("rank ID < 0")
		panic(err)
	} else if dpu_id < 0 {
		err := errors.New("DPU ID < 0")
		panic(err)
	}

	this.channel_id = channel_id
	this.rank_id = rank_id
	this.dpu_id = dpu_id

	this.t_refresh = command_line_parser.IntParameter("t_refresh")
	if this.t_refresh <= 0 {
		err := errors.New("t_refresh <= 0")
		panic(err)
	}

	this.cycles = 0
	this.next_refresh_cycle = this.t_refresh
	this.memory_controller = nil

	name := fmt.Sprintf("RefreshManager[%d_%d_%d]", channel_id, rank_id, dpu_id)
	this.stat_factory = new(misc.StatFactory)
	this.stat_factory.Init(name)
}

func (this *RefreshManager) Fini() {
}

func (this *RefreshManager) ConnectMemoryController(memory_controller *MemoryController) {
	if this.memory_controller != nil {
		err := errors.New("memory controller is already connected")
		panic(err)
	}

	this.memory_controller = memory_controller
}

func (this *RefreshManager) MemoryController() *MemoryController {
	if this.memory_controller == nil {
		err := errors.New("refresh manager is not connected to a memory controller")
		panic(err)
	}

	return this.memory_controller
}

func (this *RefreshManager) Tick() {
	this.cycles++

	if this.memory_controller == nil {
		return
	}

	for this.cycles >= this.next_refresh_cycle {
		if this.memory_controller.ScheduleRefresh(this.cycles) {
			this.stat_factory.Increment("num_refresh_requests", 1)
			this.next_refresh_cycle += this.t_refresh
		} else {
			// If the controller cannot accept a refresh yet, retry next cycle.
			return
		}
	}
}

func (this *RefreshManager) Cycles() int64 {
	return this.cycles
}

