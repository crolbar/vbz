package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"syscall"
	"time"
	"vbz/audioCapture"
	"vbz/bpm"
	"vbz/fft"
	"vbz/hues"
	"vbz/led"
	"vbz/settings"
	"vbz/ui"

	tea "github.com/charmbracelet/bubbletea"
	lb "github.com/crolbar/lipbalm"
	"github.com/gen2brain/malgo"
)

type VBZ struct {
	p     *tea.Program
	led   *led.LED
	audio *audioCapture.AudioCapture
	bpm   *bpm.BPM
	fft   *fft.FFT
	hues  *hues.Hues

	ui ui.Ui

	settings *settings.Settings

	shouldNotEnterTui bool
}

const SampleRate float64 = 10000

type InputEvent struct {
	Sec   int64
	Usec  int64
	Type  uint16
	Code  uint16
	Value int32
}

func keeb(vbz VBZ) {
	devname := "/dev/input/event26"
	fd, err := syscall.Open(devname, syscall.O_RDONLY, 0644)
	if err != nil {
		panic(err)
	}

	var evt InputEvent

	epfd, err := syscall.EpollCreate1(0)
	if err != nil {
		fmt.Println("Error creating epoll:", err)
		return
	}
	defer syscall.Close(epfd)

	ev := &syscall.EpollEvent{
		Events: syscall.EPOLLIN,
		Fd:     int32(fd),
	}
	err = syscall.EpollCtl(epfd, syscall.EPOLL_CTL_ADD, fd, ev)
	if err != nil {
		fmt.Println("Error adding fd to epoll:", err)
		return
	}

	var data []byte = make([]byte, 24*64) // 64 input events (sizeof(input_event) == 24)

	println("connected")

	hue := hues.InitHues()

	lastUp := time.Now()

	for {
		epollEvents := make([]syscall.EpollEvent, 1)
		n, err := syscall.EpollWait(epfd, epollEvents, 10)

		hueRate := 0.008
		if since := time.Since(lastUp); since > time.Millisecond*20 {
			o := math.Max(1-(float64(since.Milliseconds())/500), 0)
			fmt.Println(o)

			vbz.led.SetVibe(hue, o)
			hueRate = o/50
		}

		if n > 0 {
			_, err = syscall.Read(fd, data)

			reader := bytes.NewReader(data[0:24])

			err = binary.Read(reader, binary.LittleEndian, &evt)
			if err != nil {
				panic("binary.Read Error:" + err.Error())
			}

			// fmt.Println("red", evt)

			vbz.led.SetVibe(hue, 0.1)
			hue.UpdateHues(hueRate, 1)
			lastUp = time.Now()
		}
	}
}

func main() {
	vbz, err := initVBZ()
	if err != nil {
		fmt.Println(lb.SetColor(lb.Color(1), err.Error()))
		return
	}
	if vbz.shouldNotEnterTui {
		return
	}

	// vbz.audio.StartDev()

	go keeb(vbz)

	select {}
	// *vbz.p = *tea.NewProgram(vbz, tea.WithAltScreen(), tea.WithMouseCellMotion())
	// if _, err := vbz.p.Run(); err != nil {
	// 	fmt.Println(err)
	// 	return
	// }

	vbz.audio.Dev.Uninit()
	if vbz.led.Conn != nil {
		vbz.led.Conn.Close()
	}
	if vbz.audio.Ctx != nil {
		_ = vbz.audio.Ctx.Uninit()
		vbz.audio.Ctx.Free()
	}

	vbz.audio.Dev.Uninit()
	if vbz.led.Conn != nil {
		vbz.led.Conn.Close()
	}
	if vbz.audio.Ctx != nil {
		_ = vbz.audio.Ctx.Uninit()
		vbz.audio.Ctx.Free()
	}
}

func (v VBZ) Init() tea.Cmd {
	return nil
}

func (v VBZ) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			return v, tea.Quit
		}
	case tea.WindowSizeMsg:
		v.ui.SetSize(msg)
	case Refresh:
	}

	cmd = v.ui.Update(msg)

	return v, cmd
}

func (v VBZ) View() string {
	return v.ui.View()
}

func (v *VBZ) onData() malgo.DataProc {
	return func(pOutputSample, pInputSamples []byte, frameCount uint32) {
		samples, _ := byteToU8(pInputSamples)
		v.fft.UpdateFFT(samples)
		v.fft.UpdatePeakAmps()
		v.bpm.UpdateBPM(samples)
		v.hues.UpdateHues(v.settings.HueRate, v.bpm.Bpm)

		if !v.settings.NoLeds && v.led.Conn != nil {
			v.led.SetVibe(v.hues, v.fft.PeakLowAmp)
		}

		v.triggerRefresh()
		time.Sleep(1 * time.Millisecond)
	}
}
