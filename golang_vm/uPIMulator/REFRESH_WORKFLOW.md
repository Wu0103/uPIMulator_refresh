# Refresh 工作流程详解

## 一、Refresh 生命周期

### 1.1 完整流程图

```
┌─────────────────────────────────────────────────────────────────┐
│                    Refresh 生命周期                              │
└─────────────────────────────────────────────────────────────────┘

时间轴（内存周期）:

Cycle 0 (t_refresh 周期到达)
  │
  ├─→ RefreshManager.Tick()
  │     ├─ 检测到 cycles == next_refresh_cycle
  │     ├─ 创建 REFRESH MemoryCommand
  │     └─ 推送到 priority_q
  │
Cycle 1
  │
  ├─→ MemoryController.ServicePriorityQ()
  │     ├─ 从 priority_q 弹出 refresh 命令
  │     └─ 推送到 memory_command_q
  │
Cycle 2
  │
  ├─→ MemoryController.ServiceMemoryCommandQ()
  │     ├─ 从 memory_command_q 弹出 refresh 命令
  │     └─ 推送到 row_buffer.input_q
  │
Cycle 3-N (等待阶段)
  │
  ├─→ RowBuffer.ServiceInputQ()
  │     ├─ 检查条件：
  │     │   ├─ activation_q 为空 ✓
  │     │   ├─ io_q 为空 ✓
  │     │   ├─ bus_q 为空 ✓
  │     │   ├─ precharge_q 为空 ✓
  │     │   ├─ refresh_q 为空 ✓
  │     │   └─ row_address == nil ✓
  │     └─ 推送到 refresh_q
  │
Cycle N+1
  │
  ├─→ RowBuffer.ServiceRefreshQ()
  │     ├─ refresh_q 开始计时（t_rfc 延迟）
  │     └─ 等待 t_rfc 周期
  │
Cycle N+2 到 N+1+t_rfc (执行阶段)
  │
  ├─→ RowBuffer.refresh_q.Cycle()
  │     ├─ 每个周期递减延迟计数
  │     └─ 阻塞所有新操作
  │
Cycle N+2+t_rfc (完成)
  │
  ├─→ RowBuffer.ServiceRefreshQ()
  │     ├─ refresh_q.CanPop() == true
  │     ├─ 弹出 refresh 命令
  │     └─ 推送到 ready_q
  │
Cycle N+3+t_rfc
  │
  ├─→ MemoryController.ServiceRowBuffer()
  │     ├─ 从 ready_q 弹出 refresh 命令
  │     └─ Refresh 完成（不需要返回数据）
  │
Cycle N+4+t_rfc
  │
  └─→ 系统恢复正常，可以执行正常操作
```

---

## 二、Refresh 与正常访问的交互

### 2.1 正常访问流程（无 Refresh）

```
DMA命令 → InputQ → Scheduler → MemoryCommandQ → RowBuffer → MRAM
           ↓                                         ↑
         WaitQ ← ReadyQ ← RowBuffer ←──────────────┘
```

### 2.2 Refresh 插入后的流程

```
时间 T0: 正常访问正在进行
  └─→ READ 命令在 bus_q 中执行

时间 T1: Refresh 触发
  └─→ Refresh 命令进入 priority_q

时间 T2: Refresh 进入 memory_command_q
  └─→ 但 RowBuffer 正在处理 READ，Refresh 等待

时间 T3: READ 完成
  └─→ RowBuffer 空闲，Refresh 可以进入

时间 T4-T4+t_rfc: Refresh 执行
  └─→ 所有新操作被阻塞

时间 T4+t_rfc: Refresh 完成
  └─→ 系统恢复正常
```

### 2.3 冲突场景

**场景 1: Refresh 等待正常访问完成**
```
时间轴:
  T0: READ 在 bus_q 中（剩余 5 周期）
  T1: Refresh 触发，进入 priority_q
  T2: Refresh 进入 memory_command_q
  T3: Refresh 进入 row_buffer.input_q
  T4: READ 完成，Refresh 可以进入 refresh_q
  T5-T5+t_rfc: Refresh 执行
```

**场景 2: 正常访问等待 Refresh 完成**
```
时间轴:
  T0: Refresh 在 refresh_q 中（剩余 100 周期）
  T1: 新的 READ 请求到达
  T2: READ 进入 row_buffer.input_q
  T3-T3+t_rfc: READ 等待 Refresh 完成
  T4: Refresh 完成
  T5: READ 可以开始执行
```

---

## 三、关键时序点

### 3.1 Refresh 触发时机

```
RefreshManager 内部状态:
  cycles: 当前周期计数
  next_refresh_cycle: 下一次刷新周期

每个 Cycle:
  cycles++
  if cycles == next_refresh_cycle:
    触发 refresh
    next_refresh_cycle += t_refresh
```

**示例**：
```
t_refresh = 7800

Cycle 0:   cycles = 0,   next_refresh_cycle = 7800
Cycle 1:   cycles = 1,   next_refresh_cycle = 7800
...
Cycle 7799: cycles = 7799, next_refresh_cycle = 7800
Cycle 7800: cycles = 7800, next_refresh_cycle = 7800 → 触发 refresh
Cycle 7801: cycles = 7801, next_refresh_cycle = 15600
...
Cycle 15599: cycles = 15599, next_refresh_cycle = 15600
Cycle 15600: cycles = 15600, next_refresh_cycle = 15600 → 触发 refresh
```

### 3.2 Refresh 执行时序

```
Refresh 命令在 refresh_q 中的延迟:
  refresh_q.Init(1, t_rfc)  // 容量1，延迟t_rfc

进入 refresh_q 时:
  refresh_q.Push(refresh_command)
  // 内部开始计时

每个 Cycle:
  refresh_q.Cycle()
  // 延迟计数递减

t_rfc 周期后:
  refresh_q.CanPop() == true
  // 可以弹出
```

**示例**（t_rfc = 260）：
```
Cycle N:   refresh_q.Push(refresh)  // 延迟 = 260
Cycle N+1: refresh_q.Cycle()         // 延迟 = 259
Cycle N+2: refresh_q.Cycle()        // 延迟 = 258
...
Cycle N+259: refresh_q.Cycle()      // 延迟 = 1
Cycle N+260: refresh_q.Cycle()      // 延迟 = 0
Cycle N+261: refresh_q.CanPop() == true
```

---

## 四、状态转换图

### 4.1 Refresh 命令的状态

```
[创建] → [priority_q] → [memory_command_q] → [input_q] → [refresh_q] → [ready_q] → [完成]
  │          │                │                 │            │            │
  │          │                │                 │            │            │
  │          │                │                 │            │            └─→ 完成，不需要返回数据
  │          │                │                 │            │
  │          │                │                 │            └─→ 执行 t_rfc 周期
  │          │                │                 │
  │          │                │                 └─→ 等待所有队列为空
  │          │                │
  │          │                └─→ 等待进入 RowBuffer
  │          │
  │          └─→ 等待进入 memory_command_q
  │
  └─→ RefreshManager 创建
```

### 4.2 系统状态转换

```
正常状态
  │
  ├─→ Refresh 触发
  │     │
  │     ├─→ Refresh 等待状态（等待队列清空）
  │     │     │
  │     │     └─→ Refresh 执行状态（t_rfc 周期）
  │     │           │
  │     │           └─→ Refresh 完成
  │     │                 │
  │     └─────────────────┘
  │
  └─→ 恢复正常状态
```

---

## 五、性能影响时间线

### 5.1 理想情况（无冲突）

```
时间轴:
  T0:    正常访问
  T1:    正常访问
  ...
  T7800: Refresh 触发
  T7801: Refresh 执行（260 周期）
  T8061: Refresh 完成
  T8062: 正常访问恢复
  ...
  T15600: 下一个 Refresh 触发
```

**性能影响**：
- Refresh 时间：260 周期
- 总时间：7800 周期
- 开销：260 / 7800 ≈ 3.3%

### 5.2 冲突情况（有正常访问）

```
时间轴:
  T0:    正常访问（READ，剩余 50 周期）
  T7800: Refresh 触发
  T7801: Refresh 等待 READ 完成
  T7850: READ 完成，Refresh 开始执行
  T8110: Refresh 完成（260 周期）
  T8111: 正常访问恢复
```

**性能影响**：
- Refresh 等待时间：50 周期
- Refresh 执行时间：260 周期
- 总阻塞时间：310 周期
- 开销：310 / 7800 ≈ 4.0%

### 5.3 最坏情况（多个操作排队）

```
时间轴:
  T0:    正常访问1（READ，剩余 100 周期）
  T10:   正常访问2（WRITE，剩余 80 周期）
  T20:   正常访问3（READ，剩余 60 周期）
  T7800: Refresh 触发
  T7801: Refresh 等待所有操作完成
  T180:  所有操作完成，Refresh 开始执行
  T440:  Refresh 完成（260 周期）
  T441:  正常访问恢复
```

**性能影响**：
- Refresh 等待时间：180 周期
- Refresh 执行时间：260 周期
- 总阻塞时间：440 周期
- 开销：440 / 7800 ≈ 5.6%

---

## 六、关键设计决策说明

### 6.1 为什么 Refresh 绕过调度器？

**原因**：
1. **硬性要求**：Refresh 是 DRAM 的硬性要求，不能延迟太久
2. **优先级最高**：Refresh 必须优先于所有正常访问
3. **简化实现**：绕过调度器可以避免复杂的优先级处理

**影响**：
- 优点：确保 refresh 及时执行
- 缺点：可能打断调度器的优化

### 6.2 为什么 Refresh 需要等待队列清空？

**原因**：
1. **状态一致性**：Refresh 需要确保所有行都已关闭
2. **避免冲突**：不能在有未完成操作时执行 refresh
3. **符合实际**：实际 DRAM 也需要类似的状态

**影响**：
- 优点：保证数据一致性
- 缺点：可能增加等待时间

### 6.3 为什么 Refresh 需要 t_rfc 延迟？

**原因**：
1. **模拟实际**：实际 DRAM refresh 需要时间
2. **时序准确**：t_rfc 是 DRAM 标准参数
3. **阻塞模拟**：模拟 refresh 期间的阻塞行为

**影响**：
- 优点：更真实的模拟
- 缺点：增加延迟

---

## 七、调试和监控建议

### 7.1 关键监控点

1. **Refresh 触发频率**：
   - 应该每 t_refresh 周期触发一次
   - 监控：`num_refreshes` 统计

2. **Refresh 延迟**：
   - 从触发到完成的时间
   - 监控：添加 `refresh_latency` 统计

3. **Refresh 冲突**：
   - Refresh 期间被阻塞的请求数
   - 监控：添加 `refresh_conflicts` 统计

4. **性能影响**：
   - Refresh 导致的带宽损失
   - 监控：对比有无 refresh 的性能

### 7.2 日志建议

**关键日志点**：
```
[Refresh] Cycle X: Refresh triggered
[Refresh] Cycle Y: Refresh entered priority_q
[Refresh] Cycle Z: Refresh entered memory_command_q
[Refresh] Cycle W: Refresh waiting for queues to clear
[Refresh] Cycle V: Refresh started execution (t_rfc cycles)
[Refresh] Cycle V+t_rfc: Refresh completed
```

---

## 八、总结

### 8.1 Refresh 工作方式

1. **定时触发**：每 t_refresh 周期触发一次
2. **优先级执行**：通过优先级队列绕过调度器
3. **等待条件**：等待所有队列清空，行已关闭
4. **执行延迟**：执行 t_rfc 周期
5. **完成恢复**：完成后系统恢复正常

### 8.2 关键影响

1. **性能开销**：~3-5% 的性能下降
2. **延迟增加**：平均增加 ~8-10 周期
3. **阻塞行为**：Refresh 期间阻塞所有操作

### 8.3 设计优势

1. **模块化**：独立的 RefreshManager
2. **优先级**：确保 refresh 及时执行
3. **准确性**：符合 DRAM 标准
4. **可配置**：参数可调

