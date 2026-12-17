/** 等 ICE 收集完成；拿到首条候选后最多再等 800 ms，避免多网卡拖慢入房。 */
export function waitIceGathering(pc: RTCPeerConnection): Promise<void> {
  return new Promise((resolve) => {
    if (pc.iceGatheringState === 'complete') {
      resolve()
      return
    }
    let timer: number | undefined
    const finish = () => {
      if (timer !== undefined) window.clearTimeout(timer)
      pc.removeEventListener('icecandidate', onCandidate)
      pc.removeEventListener('icegatheringstatechange', onState)
      resolve()
    }
    const onCandidate = (e: RTCPeerConnectionIceEvent) => {
      if (!e.candidate) finish()
      else if (timer === undefined) timer = window.setTimeout(finish, 800)
    }
    const onState = () => {
      if (pc.iceGatheringState === 'complete') finish()
    }
    pc.addEventListener('icecandidate', onCandidate)
    pc.addEventListener('icegatheringstatechange', onState)
  })
}
