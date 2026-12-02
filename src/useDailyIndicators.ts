import { ref, watch } from 'vue'
import { request, type IndicatorPoint } from './model'

export function useDailyIndicators(
  symbol: () => string,
  through: () => number,
  onExpired: () => void,
) {
  const points = ref<IndicatorPoint[]>(),
    error = ref(false),
    retry = ref(0)
  watch(
    () => [symbol(), through(), retry.value] as const,
    async ([symbol, end], _, onCleanup) => {
      let active = true
      onCleanup(() => {
        active = false
      })
      points.value = undefined
      error.value = false
      if (!end) return
      try {
        const result = await request<IndicatorPoint[]>(
          'indicators?symbol=' + encodeURIComponent(symbol) + '&day=' + end,
        )
        if (active) points.value = result
      } catch (e) {
        if (!active) return
        if ((e as { status?: number }).status === 401) onExpired()
        else error.value = true
      }
    },
    { immediate: true },
  )
  return {
    points,
    error,
    retry: () => {
      retry.value++
    },
  }
}
