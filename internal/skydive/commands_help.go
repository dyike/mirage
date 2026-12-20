package skydive

import (
	"fmt"
	"io"
)

func PrintCommands(w io.Writer, args []string) {
	fmt.Fprintln(w, "Skydive Computer Use · 本机 Perch 根据本轮请求和最新远程画面逐步决策")
	fmt.Fprintln(w, "click、move、drag、scroll、type、key、wait、done")
	fmt.Fprintln(w, "坐标使用截图像素。key 组合键按顺序按下、反序松开。type 只输入文字。")
	if len(args) != 0 {
		fmt.Fprintln(w, "离线无法预测动作。开启 PERCH_REALTIME_DEBUG=1 查看实际 computer.step。")
	}
}
