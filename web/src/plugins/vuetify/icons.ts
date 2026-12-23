import { h } from 'vue'
import { Icon } from '@iconify/vue/offline'
import { aliases } from 'vuetify/iconsets/mdi'
import '@/@iconify/icons-bundle'

const alertTypeIcon = {
  success: 'mdi-check-circle-outline',
  info: 'mdi-information-outline',
  warning: 'mdi-alert-outline',
  error: 'mdi-alert-circle-outline',
}

const modifiedAliases = Object.assign({}, aliases, alertTypeIcon)

const HYPHEN_PREFIX_RE = /^(mdi|tabler|lucide|line-md|material-symbols)-(.+)$/

function normalizeIconName(icon: unknown): unknown {
  if (typeof icon !== 'string') return icon
  const trimmed = icon.trim()
  const match = HYPHEN_PREFIX_RE.exec(trimmed)
  return match ? `${match[1]}:${match[2]}` : trimmed
}

export const iconify = {
  component: (props: any) => h(Icon, { ...props, icon: normalizeIconName(props.icon) }),
}

export const icons = {
  defaultSet: 'iconify',
  mergedAliases: modifiedAliases,
  sets: {
    iconify,
  },
}
