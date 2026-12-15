import { getYoMuseThemePalette } from '@/utils/themePalette'
import type { VuetifyOptions } from 'vuetify'

/** YoMuse Swiss Columns VI v1.0 双主题：暗房黑（默认）与瑞士白。 */
const theme: VuetifyOptions['theme'] = {
  defaultTheme: 'dark',
  themes: {
    dark: getYoMuseThemePalette('dark'),
    light: getYoMuseThemePalette('light'),
  },
}

export default theme
