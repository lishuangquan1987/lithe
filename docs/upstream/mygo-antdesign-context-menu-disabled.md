# mygo-antdesign Issue 草稿：菜单项缺少禁用与原因

**标题：** `feat(menu): let ContextMenuItem be disabled and explain why`

## 现象与期望

`ant.ContextMenuItem` 当前只有 Label / Danger / ID，不能绑定 Disabled 状态，
也没有 Tooltip 或禁用原因字段。Lithe 的右键菜单要求写操作忙时禁用写项、
当前分支不能删除时显示原因；使用当前 API 只能把所有项目显示为可用，或
退回 MyGo 原生 Menu 的外观。

期望菜单项能按信号禁用，并在禁用时通过 Tooltip 或无障碍描述说明原因。

## 最小复现

在 `ant.ContextMenu` 中放置一个写操作项，在写操作进行中把对应信号置为
busy；当前无受支持的 Disabled/Tooltip 选项，点击仍会进入回调。

## 版本与环境

- Go 1.27.3，Windows amd64。
- MyGo `v1.0.0-beta.14`。
- mygo-antdesign `v2.0.1-0.20261228133457-27204d15a4ac`。

## 实际影响

Lithe M1 只能在菜单打开前不提供该操作，或在调用者里二次检查；无法以符合
Ant Design 的方式向用户解释禁用原因，键盘和辅助技术也无法读取禁用状态。

## 临时绕过

Lithe 使用 MyGo 原生 `Element.ContextMenu`（支持 Menu 项的禁用/状态）并
在回调中再次检查写队列；没有复制或修改库内部实现。移除条件是 ant 的
ContextMenu 支持同等能力。

提交前仍需在
<https://github.com/lishuangquan1987/mygo-antdesign/issues> 搜索重复 Issue；
本文件是待提交草稿，不代表已经提交。
