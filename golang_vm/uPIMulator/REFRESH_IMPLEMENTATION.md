# Refresh 机制实现方案

## 一、代码结构分析

当前代码结构：
- `src/device/simulator/dpu/dram/` - DPU端DRAM模拟
  - `memory_command.go` - 内存命令定义
  - `memory_controller.go` - 内存控制器
  - `row_buffer.go` - 行缓冲区
  - `memory_scheduler.go` - 内存调度器
  - `mram.go` - MRAM存储

## 二、设计思路

参考 Ramulator2 的设计，采用以下策略：

1. **模块化设计**：独立的 RefreshManager 管理 refresh 逻辑
2. **优先级队列**：refresh 命令通过优先级队列，优先于正常命令执行
3. **定时触发**：基于 t_refresh (nREFI) 周期定期生成 refresh 命令
4. **时序模拟**：refresh 执行需要 t_rfc (nRFC) 周期

## 三、详细修改方案

### 修改 1: memory_command.go

**文件**: `src/device/simulator/dpu/dram/memory_command.go`

**修改内容**:
```go
// 1. 在 MemoryOperation 枚举中添加 REFRESH
const (
    ACTIVATION MemoryOperation = iota
    READ
    WRITE
    PRECHARGE
    REFRESH  // 新增
)

// 2. 添加 InitRefresh 方法
func (this *MemoryCommand) InitRefresh(memory_operation MemoryOperation) {
    if memory_operation != REFRESH {
        err := errors.New("memory operation != REFRESH")
        panic(err)
    }
    
    this.memory_operation = memory_operation
    this.address = 0  // Refresh 不需要具体地址
    this.size = 0
    this.byte_stream = nil
    this.dma_command = nil
}
```

---

### 修改 2: 新建 refresh_manager.go

**文件**: `src/device/simulator/dpu/dram/refresh_manager.go` (新建)

**完整代码**:
```go
package dram

import (
    "errors"
    "fmt"
    "uPIMulator/src/misc"
)

type RefreshManager struct {
    channel_id int
    rank_id    int
    dpu_id     int

    t_refresh int64  // Refresh interval (nREFI) - 刷新间隔周期数
    t_rfc     int64  // Refresh cycle time (nRFC) - 刷新操作持续时间
    
    cycles            int64  // 当前周期计数
    next_refresh_cycle int64 // 下一次刷新周期
    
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
    this.t_rfc = command_line_parser.IntParameter("t_rfc")

    if this.t_refresh <= 0 {
        err := errors.New("t_refresh <= 0")
        panic(err)
    } else if this.t_rfc <= 0 {
        err := errors.New("t_rfc <= 0")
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

func (this *RefreshManager) StatFactory() *misc.StatFactory {
    return this.stat_factory
}

func (this *RefreshManager) Tick() {
    this.cycles++

    // 检查是否到达刷新时间
    if this.cycles == this.next_refresh_cycle {
        // 尝试发送 refresh 命令
        if this.memory_controller != nil && this.memory_controller.CanPushPriority() {
            memory_command := new(MemoryCommand)
            memory_command.InitRefresh(REFRESH)

            this.memory_controller.PushPriority(memory_command)
            
            // 设置下一次刷新时间
            this.next_refresh_cycle += this.t_refresh
            
            this.stat_factory.Increment("num_refreshes", 1)
        }
        // 如果无法推送（队列满），下次周期再试（不更新 next_refresh_cycle）
        // 这样可以确保 refresh 不会被无限延迟
    }
}
```

---

### 修改 3: memory_controller.go

**文件**: `src/device/simulator/dpu/dram/memory_controller.go`

**修改点**:

#### 3.1 添加字段
```go
type MemoryController struct {
    // ... 现有字段 ...
    
    refresh_manager    *RefreshManager  // 新增
    priority_q         *MemoryCommandQ  // 新增：优先级队列（用于refresh）
    // ... 其他字段 ...
}
```

#### 3.2 修改 Init 方法
```go
func (this *MemoryController) Init(...) {
    // ... 现有初始化代码 ...
    
    // 初始化 refresh 管理器
    this.refresh_manager = new(RefreshManager)
    this.refresh_manager.Init(channel_id, rank_id, dpu_id, command_line_parser)
    
    // 初始化优先级队列
    this.priority_q = new(MemoryCommandQ)
    this.priority_q.Init(-1, 0)
    
    // ... 其他初始化 ...
}
```

#### 3.3 修改 Fini 方法
```go
func (this *MemoryController) Fini() {
    this.memory_scheduler.Fini()
    this.row_buffer.Fini()
    this.refresh_manager.Fini()  // 新增

    this.input_q.Fini()
    this.wait_q.Fini()
    this.memory_command_q.Fini()
    this.ready_q.Fini()
    this.priority_q.Fini()  // 新增
}
```

#### 3.4 添加连接方法
```go
func (this *MemoryController) ConnectRefreshManager() {
    this.refresh_manager.ConnectMemoryController(this)
}
```

#### 3.5 添加优先级队列方法
```go
func (this *MemoryController) CanPushPriority() bool {
    return this.priority_q.CanPush(1)
}

func (this *MemoryController) PushPriority(memory_command *MemoryCommand) {
    if !this.CanPushPriority() {
        err := errors.New("priority queue cannot be pushed")
        panic(err)
    }
    this.priority_q.Push(memory_command)
}
```

#### 3.6 修改 Cycle 方法
```go
func (this *MemoryController) Cycle() {
    // 1. 首先处理 refresh（最高优先级）
    this.refresh_manager.Tick()  // 检查并生成 refresh 命令
    this.ServicePriorityQ()       // 处理优先级队列中的 refresh 命令
    
    // 2. 然后处理正常流程
    this.ServiceInputQ()
    this.ServiceScheduler()
    this.ServiceMemoryCommandQ()
    this.ServiceRowBuffer()
    this.ServiceWaitQ()

    // 3. 更新所有组件
    this.memory_scheduler.Cycle()
    this.row_buffer.Cycle()

    this.input_q.Cycle()
    this.wait_q.Cycle()
    this.memory_command_q.Cycle()
    this.ready_q.Cycle()
    this.priority_q.Cycle()  // 新增

    this.stat_factory.Increment("memory_cycle", 1)
}
```

#### 3.7 添加 ServicePriorityQ 方法
```go
func (this *MemoryController) ServicePriorityQ() {
    // 优先处理 refresh 命令，直接进入 memory_command_q
    // 这样可以绕过调度器，确保 refresh 优先执行
    if this.priority_q.CanPop(1) && this.memory_command_q.CanPush(1) {
        memory_command := this.priority_q.Pop()
        this.memory_command_q.Push(memory_command)
    }
}
```

#### 3.8 修改 ServiceRowBuffer 方法
```go
func (this *MemoryController) ServiceRowBuffer() {
    if this.row_buffer.CanPop() {
        memory_command := this.row_buffer.Pop()

        memory_operation := memory_command.MemoryOperation()
        if memory_operation == ACTIVATION {
            return
        } else if memory_operation == PRECHARGE {
            return
        } else if memory_operation == REFRESH {  // 新增
            // Refresh 操作不需要返回数据，直接完成
            return
        } else if memory_operation == READ {
            // ... 现有代码 ...
        } else if memory_operation == WRITE {
            // ... 现有代码 ...
        } else {
            err := errors.New("memory operation is not valid")
            panic(err)
        }
    }
}
```

#### 3.9 修改 IsEmpty 方法
```go
func (this *MemoryController) IsEmpty() bool {
    return this.memory_scheduler.IsEmpty() &&
        this.row_buffer.IsEmpty() &&
        this.input_q.IsEmpty() &&
        this.wait_q.IsEmpty() &&
        this.memory_command_q.IsEmpty() &&
        this.ready_q.IsEmpty() &&
        this.priority_q.IsEmpty()  // 新增
}
```

---

### 修改 4: row_buffer.go

**文件**: `src/device/simulator/dpu/dram/row_buffer.go`

**修改点**:

#### 4.1 添加字段
```go
type RowBuffer struct {
    // ... 现有字段 ...
    
    t_rfc int64  // 新增：Refresh cycle time
    
    refresh_q *MemoryCommandQ  // 新增：Refresh 队列
    // ... 其他字段 ...
}
```

#### 4.2 修改 Init 方法
```go
func (this *RowBuffer) Init(...) {
    // ... 现有初始化代码 ...
    
    this.t_rfc = command_line_parser.IntParameter("t_rfc")
    
    // ... 其他队列初始化 ...
    
    this.refresh_q = new(MemoryCommandQ)
    this.refresh_q.Init(1, this.t_rfc)  // 容量为1，延迟为t_rfc
}
```

#### 4.3 修改 Fini 方法
```go
func (this *RowBuffer) Fini() {
    this.input_q.Fini()
    this.ready_q.Fini()
    this.activation_q.Fini()
    this.io_q.Fini()
    this.bus_q.Fini()
    this.precharge_q.Fini()
    this.refresh_q.Fini()  // 新增
}
```

#### 4.4 修改 Cycle 方法
```go
func (this *RowBuffer) Cycle() {
    this.ServiceInputQ()
    this.ServiceActivationQ()
    this.ServiceIoQ()
    this.ServiceBusQ()
    this.ServicePrechargeQ()
    this.ServiceRefreshQ()  // 新增

    this.input_q.Cycle()
    this.ready_q.Cycle()
    this.activation_q.Cycle()
    this.io_q.Cycle()
    this.bus_q.Cycle()
    this.precharge_q.Cycle()
    this.refresh_q.Cycle()  // 新增
}
```

#### 4.5 修改 ServiceInputQ 方法
```go
func (this *RowBuffer) ServiceInputQ() {
    if this.input_q.CanPop(1) {
        memory_command, _ := this.input_q.Front(0)

        memory_operation := memory_command.MemoryOperation()
        if memory_operation == ACTIVATION {
            // ... 现有代码 ...
        } else if memory_operation == READ {
            // ... 现有代码 ...
        } else if memory_operation == WRITE {
            // ... 现有代码 ...
        } else if memory_operation == PRECHARGE {
            // ... 现有代码 ...
        } else if memory_operation == REFRESH {  // 新增
            // Refresh 需要确保所有行都已关闭
            // 只有在所有队列都为空且没有打开的行时才能执行
            if this.activation_q.IsEmpty() && this.io_q.IsEmpty() && 
               this.bus_q.IsEmpty() && this.precharge_q.IsEmpty() &&
               this.refresh_q.IsEmpty() && this.row_address == nil {
                this.refresh_q.Push(memory_command)
                this.input_q.Pop()
            }
        } else {
            err := errors.New("memory operation is not valid")
            panic(err)
        }
    }
}
```

#### 4.6 添加 ServiceRefreshQ 方法
```go
func (this *RowBuffer) ServiceRefreshQ() {
    if this.refresh_q.CanPop(1) && this.ready_q.CanPush(1) {
        memory_command := this.refresh_q.Pop()
        
        // Refresh 操作：确保所有行都已关闭
        // 如果之前有打开的行，应该已经在 ServiceInputQ 中被阻止
        // 这里再次检查以确保安全
        if this.row_address != nil {
            // 如果有打开的行，先写回（虽然理论上不应该发生）
            this.WriteToMram()
            this.row_address = nil
            this.row_buffer = nil
        }
        
        this.ready_q.Push(memory_command)
        
        this.stat_factory.Increment("num_refreshes", 1)
    }
}
```

#### 4.7 修改 IsEmpty 方法
```go
func (this *RowBuffer) IsEmpty() bool {
    return this.input_q.IsEmpty() && this.ready_q.IsEmpty() && 
        this.activation_q.IsEmpty() &&
        this.io_q.IsEmpty() &&
        this.bus_q.IsEmpty() &&
        this.precharge_q.IsEmpty() &&
        this.refresh_q.IsEmpty()  // 新增
}
```

---

### 修改 5: main.go

**文件**: `src/main.go`

**修改内容**:
```go
func InitCommandLineParser() *misc.CommandLineParser {
    // ... 现有代码 ...
    
    // 在现有时序参数后添加 refresh 相关参数
    command_line_parser.AddOption(misc.INT, "t_rfc", "260",
        "DPU MRAM t_rfc timing parameter [cycle] (Refresh Cycle Time)")
    command_line_parser.AddOption(misc.INT, "t_refresh", "7800",
        "DPU MRAM t_refresh timing parameter [cycle] (Refresh Interval)")
    
    return command_line_parser
}
```

**默认值说明**:
- `t_refresh = 7800`: 基于 2400MHz，约 3.25μs 刷新间隔（参考 DDR4）
- `t_rfc = 260`: 基于 2400MHz，约 108ns 刷新周期时间（参考 DDR4 4Gb）

---

### 修改 6: dpu.go

**文件**: `src/device/simulator/dpu/dpu.go`

**修改内容**:
```go
func (this *Dpu) Init(...) {
    // ... 现有初始化代码 ...
    
    this.memory_controller = new(dram.MemoryController)
    this.memory_controller.Init(channel_id, rank_id, dpu_id, command_line_parser)
    this.memory_controller.ConnectMram(this.mram)
    this.memory_controller.ConnectRefreshManager()  // 新增：连接 refresh 管理器
}
```

---

## 四、实现顺序

1. **第一步**: 修改 `memory_command.go`，添加 REFRESH 类型和 InitRefresh 方法
2. **第二步**: 修改 `main.go`，添加命令行参数
3. **第三步**: 创建 `refresh_manager.go`
4. **第四步**: 修改 `memory_controller.go`，添加优先级队列和 refresh 管理器
5. **第五步**: 修改 `row_buffer.go`，添加 refresh 队列处理
6. **第六步**: 修改 `dpu.go`，连接 refresh 管理器
7. **第七步**: 编译测试

---

## 五、关键设计决策

### 5.1 Refresh 优先级
- Refresh 命令通过 `priority_q` 直接进入 `memory_command_q`，绕过调度器
- 确保 refresh 优先于所有正常命令执行

### 5.2 Refresh 时序
- Refresh 需要先确保所有行都已关闭（precharged）
- Refresh 执行需要 `t_rfc` 周期
- Refresh 期间阻塞所有其他操作

### 5.3 失败处理
- 如果 refresh 命令无法入队（队列满），下次周期再试
- 不更新 `next_refresh_cycle`，确保 refresh 不会被无限延迟

### 5.4 统计信息
- RefreshManager 统计 refresh 次数
- RowBuffer 统计 refresh 执行次数

---

## 六、测试要点

1. **基本功能**: Refresh 是否按时触发（每 t_refresh 周期）
2. **时序正确性**: Refresh 执行时间是否为 t_rfc 周期
3. **优先级**: Refresh 是否优先于正常命令执行
4. **阻塞行为**: Refresh 期间是否阻塞其他操作
5. **数据完整性**: Refresh 后数据是否正确
6. **性能影响**: Refresh 对整体性能的影响

---

## 七、注意事项

1. **MRAM vs DRAM**: 虽然模拟的是 MRAM，但 refresh 机制参考 DRAM
2. **频率域**: Refresh 使用内存频率（memory_frequency），不是逻辑频率
3. **多 DPU**: 每个 DPU 有独立的 RefreshManager
4. **配置灵活性**: 可以通过命令行参数调整 refresh 参数

---

## 八、后续优化方向

1. **Per-Bank Refresh**: 更细粒度的刷新策略
2. **Refresh-Aware Scheduling**: 调度器考虑 refresh 时间窗口
3. **Adaptive Refresh**: 根据负载动态调整 refresh 频率
4. **统计增强**: 详细的 refresh 性能分析（延迟、冲突等）

