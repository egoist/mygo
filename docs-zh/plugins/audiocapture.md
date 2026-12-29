# 音频录制采集（Audio Capture）

`audiocapture` 插件提供桌面与浏览器零 cgo、低延迟、核心 Go DSP 原语零堆分配（`RingBuffer`、`Resampler`、`ComputeLevel`、`Float32ToPCM16`、`Float32ToPCM24`、`VAD`、`WAVWriter`）的原生音频录制与系统内录能力，覆盖麦克风、线性输入及系统音频回环（Loopback）等常见场景。

在 Go 和原生 UI 应用中可直接调用（无需 `mygo.Use`），同时也导出 `audiocapture.Plugin` 与 `@mygo-plugins/audiocapture`，供 WebView 页面使用。

## 快速开始

### 直接录制为 WAV 文件

`RecordToWAV` 以恒定内存占用将采样流式写入同目录临时文件（支持 16-bit PCM、24-bit PCM 及带标准 `fact` chunk 的 32-bit Float），在 `ctx` 取消或静音超时触发时自动回填 RIFF 文件头，仅在完整成功后原子替换目标路径：

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()

res, err := audiocapture.RecordToWAV(ctx, "voice.wav", audiocapture.Options{
	Format:   audiocapture.PresetSpeech, // 16 kHz 单声道（适合 Whisper / 语音识别）
	HighPass: true,                      // 过滤直流偏移与低频底噪
})
```

### 直接录制为 `*audio.Sound` 并立即播放

```go
sound, err := audiocapture.RecordToSound(ctx, audiocapture.Options{
	Format: audiocapture.PresetStudio, // 48 kHz 立体声
})
if err == nil {
	sound.Play()
}
```

### 实时 PCM 流、电平表、波形与语音活动检测（VAD）

```go
rec, err := audiocapture.Open(audiocapture.Options{
	Format:        audiocapture.PresetSpeech,
	FrameDuration: 20 * time.Millisecond,
	HighPass:      true,
	WaveformBins:  120,
	VAD: &audiocapture.VADOptions{
		AdaptiveNoiseFloor:      true,
		SilenceTimeout:          1500 * time.Millisecond,
		RequireSpeechForTimeout: true,
		PreRoll:                 250 * time.Millisecond,
		TrimSilence:             true,
	},
	OnSpeechStart: func(at time.Duration) { fmt.Println("开始说话:", at) },
	OnSpeechEnd:   func(at, dur time.Duration) { fmt.Println("说话结束，时长:", dur) },
})
if err != nil {
	return err
}
defer rec.Close()

if err := rec.Start(); err != nil {
	return err
}

// 直接作为 io.Reader 流式输出 16-bit PCM（对接 Whisper、WebSocket、ffmpeg 等）：
_, err = io.Copy(dst, rec.PCM16Reader(ctx))
```

若需在同步回调（`OnSamples`、`OnLevel`、`OnSpeechStart`、`OnSpeechEnd`）内部停止录制，请调用非阻塞的 `rec.RequestStop()` 而非 `rec.Stop()`，避免等待当前采集协程导致死锁。

在原生 UI 中轮询实时电平（无锁、零分配）与滚动波形快照：

```go
lvl := rec.Level()          // Peak、RMS、PeakDB、RMSDB、Clipped（无锁、0 allocs）
peaks := rec.Peaks(scratch) // []audio.Peak 实时波形峰值快照
```

## 设备枚举与系统内录（Loopback）

```go
devices, err := audiocapture.Devices()
mic, err := audiocapture.DefaultDevice()
sys, err := audiocapture.SystemDevice()
```

在 `Options` 中设置 `SystemAudio: true` 即可采集系统播放音频：

| 平台 | 麦克风后端 | 系统音频内录（Loopback） |
| --- | --- | --- |
| macOS | CoreAudio HAL + AudioToolbox `AudioQueueNewInput`（进程级单一复用回调） | CoreAudio Process Tap（macOS 14.2+），支持 `ExcludePIDs` 排除指定进程 |
| Windows | WASAPI 共享模式单线程 COM worker（纯 `syscall`） | WASAPI 渲染端点 `AUDCLNT_STREAMFLAGS_LOOPBACK` |
| Linux | PulseAudio / PipeWire 异步线程主循环（`libpulse.so.0`），自动回退至 ALSA（`libasound.so.2`） | PulseAudio / PipeWire `@DEFAULT_MONITOR@` |
| 浏览器（`js/wasm`） | `getUserMedia` + `AudioWorklet` | `getDisplayMedia` 音频轨 |
| iOS / Android | `AVAudioEngine` / `AudioRecord`（`mygo-plugin.json`） | — |

在 macOS 上请求麦克风权限需在 `mygo.config.ts` 的 `macos.infoPlist` 中声明 `NSMicrophoneUsageDescription`，系统音频采集需声明 `NSAudioCaptureUsageDescription`。在 iOS 上 `mygo-plugin.json` 已附带默认 `NSMicrophoneUsageDescription`（可在 `mygo.config.ts` 的 `ios.infoPlist` 中覆盖），Android 已声明 `RECORD_AUDIO` 并在启动录音时自动申请运行时权限。桌面端可配合 [PermissionFlow](permissionflow.md) 完成权限检测与引导。

## 语音处理

语音转写、通话及边播边听的助手可以选择开启系统的语音处理：

```go
rec, err := audiocapture.Open(audiocapture.Options{
	Format:          audiocapture.PresetSpeech,
	VoiceProcessing: true,
})
if err != nil {
	return err
}
defer rec.Close()
if err := rec.Start(); err != nil {
	return err
}
p := rec.Processing() // EchoCancellation、NoiseSuppression、AutoGainControl
```

这是尽力而为的请求，不保证每个设备都支持所有处理。`Processing()` 报告最近一次成功启动的会话中后端确认启用的效果，false 也包括无法确认的情况，并不衡量实际消除的回声量。默认录音路径不变，系统内录不会请求语音处理。

| 平台 | 语音处理方式 |
| --- | --- |
| macOS | VoiceProcessingIO（48 kHz 单声道，由录音器转换至目标格式） |
| Windows | WASAPI 通信流；Windows 11 22H2+ 可通过 IAudioEffectsManager 报告已启用的端点效果 |
| Linux | PulseAudio/PipeWire module-echo-cancel（WebRTC 或 Speex，取决于服务器），不可用时回退到普通录音 |
| 浏览器（js/wasm） | MediaDevices 的回声消除、降噪和自动增益约束，通过音轨设置确认 |
| iOS / Android | 暂不处理该选项，保持普通录音 |

macOS 和 Linux 需要留空 DeviceID 使用默认麦克风。启用期间，`audio` 包的播放会切换至语音处理单元或虚拟回声消除 sink（不包含 WebView 独立播放的声音）。同一进程只能有一个此类播放路由；其他录音会话可回退为普通录音。安装或移除路由会重新打开输出设备，可能有短暂播放中断。Linux 正常 Close 会卸载模块，但进程被强制结束可能留下虚拟设备，音频服务器也可能禁止加载模块。Windows 通信流的音量衰减和路由依赖系统设置。

WebView 也支持：

```ts
const session = await startCapture({ ...PRESETS.speech, voiceProcessing: true });
console.log(session.processing);
```

## 格式预设与高性能 DSP 管线

| 预设 | 格式 | 适用场景 |
| --- | --- | --- |
| `PresetSpeech` | 16 kHz 单声道 | Whisper、语音识别（STT）、语音指令 |
| `PresetVoice` | 24 kHz 单声道 | 实时语音 AI、VoIP、WebRTC |
| `PresetCD` | 44.1 kHz 立体声 | 音乐、播客录制 |
| `PresetStudio` | 48 kHz 立体声 | 专业音频、视频配音、高保真采集 |

内置管线特性：
- **抗混叠重采样与声道转换**：预计算 Kaiser 窗 Sinc FIR 滤波器（`Resampler`），>45 dB 阻带衰减，稳定处理阶段 0 堆分配，EOF 时自动 `Flush()` 保留完整尾帧。
- **无锁单生产者单消费者环形缓冲区（`RingBuffer`）**：隔离实时音频采集与磁盘/网络抖动（`0 allocs/op`）。
- **无爆音增益与静音控制**：`SetGain` / `SetMuted` 采用 5 ms 平滑斜坡过渡。
- **直流/低频高通滤波器**：可选 80 Hz 一阶高通滤波（`HighPass: true`）。
- **语音活动检测（`VAD`）**：支持固定阈值与稳态底噪自适应追踪、防吞字预缓冲（`PreRoll`）与 `MinSpeech` 确认帧保留、静音裁剪及静音自动停止。

## 无硬件单元测试

通过 `Options.Backend` 传入 `NewToneBackend`、`NewSliceBackend` 或 `NewFakeBackend`，无需真实麦克风即可对录音流程、VAD、重采样与 WAV 输出进行确定性单元测试。

## WebView 使用（`@mygo-plugins/audiocapture`）

在 `App.Run` 之前注册插件：

```go
mygo.Use(audiocapture.New(audiocapture.PluginOptions{
	Directory: recordingsDir,
}))
```

WebView 桥接对外暴露由宿主维护的不透明设备令牌（绝不将页面字符串直接传给原生音频驱动），在调用 `Allow` 前解析设备真实 `SystemAudio` 类型，通过 `os.OpenRoot` 将 WAV 写入严格沙盒化在 `Directory` 内，并在 `OnBeforeQuit` 阶段异步完成 WAV 封尾（不阻塞主线程，同时保留 `OnQuit` 兜底）。

前端安装并调用：

```sh
bun add @mygo-plugins/audiocapture
```

```ts
import { listDevices, startCapture, recordToFile, PRESETS } from "@mygo-plugins/audiocapture";

const devices = await listDevices();

// 实时流式接收 PCM16 与电平事件：
const session = await startCapture({
  ...PRESETS.speech,
  highPass: true,
  vad: { adaptiveNoiseFloor: true, silenceTimeoutMs: 1500 },
  onLevel: (lvl) => updateMeter(lvl.rmsDB),
});
for await (const chunk of session) {
  ws.send(chunk.pcm16.buffer);
}

// 或直接流式写入磁盘 WAV（不经 IPC 传 PCM，仅回传实时电平与 VAD）：
const rec = await recordToFile("meeting.wav", { ...PRESETS.studio, systemAudio: true });
const summary = await rec.stop();
```

完整原生 UI 录音示例见 [examples/audio-capture](../../examples/audio-capture)。
