// 计算每块音频的 RMS，并在说话状态变化时通知主线程。
// requestAnimationFrame 在后台标签页会降到 0 fps，所以门控判断放在音频线程里完成。
class LevelMeter extends AudioWorkletProcessor {
  constructor() {
    super()
    this.quietBlocks = 0
    this.speaking = false
    this.holdBlocks = Math.round(0.3 / (128 / sampleRate))
  }

  static get parameterDescriptors() {
    return [{ name: 'threshold', defaultValue: 0.02, minValue: 0, maxValue: 1 }]
  }

  process(inputs, outputs, parameters) {
    const input = inputs[0] && inputs[0][0]
    let rms = 0
    if (input) {
      let sum = 0
      for (let i = 0; i < input.length; i++) sum += input[i] * input[i]
      rms = Math.sqrt(sum / input.length)
    }
    const threshold = parameters.threshold[0]
    if (rms >= threshold) {
      this.quietBlocks = 0
      if (!this.speaking) this.setSpeaking(true)
    } else if (this.speaking && ++this.quietBlocks >= this.holdBlocks) {
      this.setSpeaking(false)
    }
    if (outputs[0] && outputs[0][0]) {
      outputs[0][0].fill(0)
    }
    return true
  }

  setSpeaking(speaking) {
    this.speaking = speaking
    this.port.postMessage({ speaking })
  }
}

registerProcessor('level-meter', LevelMeter)
