<script setup lang="ts">
import api from '@/api'
import { useToast } from 'vue-toastification'
import type { MigrateResultSummary } from '@/views/strm/strmTypes'

interface MP3Report {
  dry_run?: boolean
  identifiers?: number
  system_settings?: number
  directories?: number
  subscriptions?: number
  sites?: number
  transfer_history?: number
  plugin_configs?: number
  category_yaml?: boolean
  warnings?: string[]
}

interface YoLinkReport {
  dry_run?: boolean
  accounts?: number
  decrypted_accounts?: number
  rules?: number
  media?: number
  play_key_inherited?: boolean
  warnings?: string[]
}

interface MuvyoDBReport {
  dry_run?: boolean
  accounts?: number
  rules?: number
  media?: number
  skipped_by_type?: Record<string, number>
  pending_secret_accounts?: string[]
  warnings?: string[]
}

interface MuvyoInplaceReport {
  dry_run?: boolean
  scanned?: number
  matched?: number
  converted?: number
  already_yomuse?: number
  by_storage?: Record<string, number>
  unmapped?: string[]
  errors?: string[]
}

interface MigrateFormatsResponse {
  sources?: Array<{ id: string; pg_cmd?: string }>
}

const emit = defineEmits<{ migrated: [] }>()
const toast = useToast()

const sourceTab = ref<'mp3' | 'yolink' | 'muvyo'>('mp3')
const busy = ref(false)
const result = ref<MigrateResultSummary | null>(null)
const pgExportCmd = ref(
  `docker exec -i postgresql psql -U moviepilot -d moviepilot -t -A -c "SELECT json_build_object('system_settings', COALESCE((SELECT json_object_agg(key, value) FROM systemconfig), '{}'::json), 'custom_identifiers', COALESCE((SELECT CASE WHEN json_typeof(value)='array' THEN value ELSE '[]'::json END FROM systemconfig WHERE key='CustomIdentifiers' LIMIT 1), '[]'::json), 'directories', COALESCE((SELECT CASE WHEN json_typeof(value)='array' THEN value ELSE '[]'::json END FROM systemconfig WHERE key='Directories' LIMIT 1), '[]'::json), 'subscriptions', COALESCE((SELECT json_agg(json_build_object('id', 'mp3-' || s.id::text, 'type', COALESCE(s.type,''), 'tmdbid', CASE WHEN lower(COALESCE(s.media_source,'')) IN ('themoviedb','tmdb') AND COALESCE(s.media_id,'') ~ '^[0-9]+$' THEN s.media_id::int ELSE 0 END, 'name', COALESCE(s.name,''), 'year', COALESCE(s.year,''), 'season', COALESCE(s.season,0), 'total_episode', COALESCE(s.total_episode,0), 'lack_episode', COALESCE(s.lack_episode,0), 'best_version', COALESCE(s.best_version,0), 'filter', COALESCE(s.filter,''), 'save_path', COALESCE(s.save_path,''), 'state', COALESCE(s.state,'R'), 'poster', COALESCE(s.poster,''), 'backdrop', COALESCE(s.backdrop,''), 'vote', COALESCE(s.vote,0), 'description', COALESCE(s.description,''))) FROM subscribe s), '[]'::json), 'sites', COALESCE((SELECT json_agg(json_build_object('id', 'mp3-site-' || st.id::text, 'name', COALESCE(st.name,''), 'url', COALESCE(st.url,''), 'rss', COALESCE(st.rss,''), 'cookie', COALESCE(st.cookie,''), 'ua', COALESCE(st.ua,''), 'proxy', COALESCE(st.proxy,0) <> 0, 'is_active', COALESCE(st.is_active,true))) FROM site st), '[]'::json), 'transfer_history', COALESCE((SELECT json_agg(json_build_object('src_path', COALESCE(th.src,''), 'dest_path', COALESCE(th.dest,''), 'src_storage', COALESCE(th.src_storage,'local'), 'dest_storage', COALESCE(th.dest_storage,'local'), 'file_size', COALESCE(NULLIF(th.src_fileitem->>'size','')::bigint, NULLIF(th.dest_fileitem->>'size','')::bigint, 0), 'category', COALESCE(th.category,''), 'date', COALESCE(th.date,''), 'mode', COALESCE(th.mode,'link'), 'media_type', COALESCE(th.type,''), 'title', COALESCE(th.title,''), 'year', COALESCE(th.year,''), 'tmdbid', CASE WHEN lower(COALESCE(th.media_source,'')) IN ('themoviedb','tmdb') AND COALESCE(th.media_id,'') ~ '^[0-9]+$' THEN th.media_id::int ELSE 0 END, 'seasons', COALESCE(th.seasons,''), 'episodes', COALESCE(th.episodes,''), 'status', COALESCE(th.status,true), 'errmsg', COALESCE(th.errmsg,''), 'image', COALESCE(th.image,'')) ORDER BY th.date DESC NULLS LAST, th.id DESC) FROM transferhistory th), '[]'::json));" > mp3_snapshot.json`,
)

// MP3 upload refs
const mp3DbFile = ref<File | File[] | null>(null)
const mp3SnapFile = ref<File | File[] | null>(null)
const mp3EnvFile = ref<File | File[] | null>(null)
const mp3CatFile = ref<File | File[] | null>(null)

// YoLink upload refs
const ylArchiveFile = ref<File | File[] | null>(null)
const ylDbFile = ref<File | File[] | null>(null)
const ylCredKeyFile = ref<File | File[] | null>(null)
const ylPlayKeyFile = ref<File | File[] | null>(null)
const ylInheritPlayKey = ref(true)

// Muvyo upload & inplace refs
const mvDbFile = ref<File | File[] | null>(null)
const mvStrmDir = ref('/strm')

function firstFile(val: File | File[] | null): File | null {
  if (!val) return null
  return Array.isArray(val) ? (val[0] ?? null) : val
}

function getErr(err: unknown, fallback: string) {
  if (err && typeof err === 'object' && 'message' in err && typeof err.message === 'string' && err.message) {
    return err.message
  }
  return fallback
}

async function copyPgCommand() {
  try {
    await navigator.clipboard.writeText(pgExportCmd.value)
    toast.success('已复制 MP3 PostgreSQL 只读导出命令')
  } catch {
    toast.info('请手动选中并复制上方命令')
  }
}

async function runMP3(dryRun: boolean) {
  const db = firstFile(mp3DbFile.value)
  const snap = firstFile(mp3SnapFile.value)
  const env = firstFile(mp3EnvFile.value)
  const cat = firstFile(mp3CatFile.value)
  if (!db && !snap && !env && !cat) {
    toast.error('请至少选择 user.db、mp3_snapshot.json、app.env 或 category.yaml 之一')
    return
  }
  const fd = new FormData()
  fd.append('dry_run', String(dryRun))
  if (db) fd.append('db', db)
  if (snap) fd.append('snapshot', snap)
  if (env) fd.append('app_env', env)
  if (cat) fd.append('category_yaml', cat)

  busy.value = true
  try {
    const rep = await api.post<MP3Report>('migrate/mp3', fd, {
      headers: { 'Content-Type': undefined },
      timeout: 300_000,
    })
    result.value = {
      title: dryRun ? 'MoviePilot v3 试运行预览' : 'MoviePilot v3 无损导入完成',
      dryRun,
      metrics: [
        { label: '系统设定', value: rep?.system_settings ?? 0, tone: 'primary' },
        { label: '目录规则', value: rep?.directories ?? 0 },
        { label: '活跃/历史订阅', value: rep?.subscriptions ?? 0, tone: 'success' },
        { label: 'PT / RSS 站点', value: rep?.sites ?? 0 },
        { label: '整理历史', value: rep?.transfer_history ?? 0 },
        { label: '自定义识别词', value: rep?.identifiers ?? 0 },
      ],
      warnings: rep?.warnings ?? [],
      extraLines: rep?.category_yaml ? ['已同步导入 category.yaml 二级分类规则'] : [],
    }
    toast.success(dryRun ? 'MP3 试运行预览完成' : 'MoviePilot 数据已无损导入')
    if (!dryRun) emit('migrated')
  } catch (err: unknown) {
    toast.error(getErr(err, 'MoviePilot 导入失败'))
  } finally {
    busy.value = false
  }
}

async function runYoLink(dryRun: boolean) {
  const arch = firstFile(ylArchiveFile.value)
  const db = firstFile(ylDbFile.value)
  const credKey = firstFile(ylCredKeyFile.value)
  const playKey = firstFile(ylPlayKeyFile.value)
  if (!arch && !db) {
    toast.error('请上传 YoLink strmlink.db 或包含数据目录的 .zip/.tar.gz 压缩包')
    return
  }
  const fd = new FormData()
  fd.append('dry_run', String(dryRun))
  fd.append('inherit_play_key', String(ylInheritPlayKey.value))
  if (arch) fd.append('archive', arch)
  if (db) fd.append('db', db)
  if (credKey) fd.append('credentials_key', credKey)
  if (playKey) fd.append('playback_key', playKey)

  busy.value = true
  try {
    const rep = await api.post<YoLinkReport>('migrate/yolink', fd, {
      headers: { 'Content-Type': undefined },
      timeout: 300_000,
    })
    result.value = {
      title: dryRun ? 'YoLink 试运行预览' : 'YoLink 无损导入完成',
      dryRun,
      metrics: [
        { label: '网盘账号', value: rep?.accounts ?? 0, tone: 'primary' },
        { label: '已解密凭据', value: rep?.decrypted_accounts ?? 0, tone: 'success' },
        { label: 'STRM 规则', value: rep?.rules ?? 0 },
        { label: '媒体索引', value: rep?.media ?? 0, tone: 'primary' },
        { label: '播放签名密钥', value: rep?.play_key_inherited ? '已继承' : '保留现钥', tone: rep?.play_key_inherited ? 'success' : undefined },
      ],
      warnings: rep?.warnings ?? [],
    }
    toast.success(dryRun ? 'YoLink 试运行预览完成' : 'YoLink 数据已无损导入')
    if (!dryRun) emit('migrated')
  } catch (err: unknown) {
    toast.error(getErr(err, 'YoLink 导入失败'))
  } finally {
    busy.value = false
  }
}

async function runMuvyoDB(dryRun: boolean) {
  const db = firstFile(mvDbFile.value)
  if (!db) {
    toast.error('请选择 Muvyo 的 115_files.db 数据库文件')
    return
  }
  const fd = new FormData()
  fd.append('dry_run', String(dryRun))
  fd.append('db', db)

  busy.value = true
  try {
    const rep = await api.post<MuvyoDBReport>('migrate/muvyo', fd, {
      headers: { 'Content-Type': undefined },
      timeout: 300_000,
    })
    result.value = {
      title: dryRun ? 'Muvyo 数据库试运行预览' : 'Muvyo 数据库导入完成',
      dryRun,
      metrics: [
        { label: '账号骨架', value: rep?.accounts ?? 0, tone: 'primary' },
        { label: 'STRM 规则', value: rep?.rules ?? 0 },
        { label: '媒体索引', value: rep?.media ?? 0, tone: 'success' },
      ],
      warnings: rep?.warnings ?? [],
      pendingSecrets: rep?.pending_secret_accounts ?? [],
    }
    toast.success(dryRun ? 'Muvyo 数据库预览完成' : 'Muvyo 规则与索引导入完成')
    if (!dryRun) emit('migrated')
  } catch (err: unknown) {
    toast.error(getErr(err, 'Muvyo 数据库导入失败'))
  } finally {
    busy.value = false
  }
}

async function runMuvyoInplace(dryRun: boolean) {
  if (!mvStrmDir.value.trim()) {
    toast.error('请填写本地 Muvyo STRM 目录路径')
    return
  }
  busy.value = true
  try {
    const rep = await api.post<MuvyoInplaceReport>(
      'migrate/muvyo',
      { output_dir: mvStrmDir.value.trim(), dry_run: dryRun },
      { timeout: 300_000 },
    )
    const storageLines = Object.entries(rep?.by_storage ?? {}).map(([k, v]) => `通道 ${k}：命中 ${v} 个 .strm`)
    result.value = {
      title: dryRun ? 'Muvyo STRM 原地迁移预览' : 'Muvyo STRM 原地迁移完成',
      dryRun,
      metrics: [
        { label: '扫描 STRM', value: rep?.scanned ?? 0 },
        { label: '识别旧链接', value: rep?.matched ?? 0, tone: 'primary' },
        { label: dryRun ? '预计转换' : '已原地重写', value: rep?.converted ?? 0, tone: 'success' },
        { label: '已是 YOMUSE', value: rep?.already_yomuse ?? 0 },
      ],
      warnings: [
        ...(rep?.unmapped?.length ? [`未映射通道（请先导入 115_files.db）：${rep.unmapped.join(', ')}`] : []),
        ...(rep?.errors ?? []),
      ],
      extraLines: storageLines,
    }
    toast.success(dryRun ? 'Muvyo STRM 原地迁移预览完成' : 'Muvyo STRM 已原地切换为 YOMUSE 签名链接')
    if (!dryRun) emit('migrated')
  } catch (err: unknown) {
    toast.error(getErr(err, 'Muvyo 原地迁移失败'))
  } finally {
    busy.value = false
  }
}

onMounted(async () => {
  try {
    const info = await api.get<MigrateFormatsResponse>('migrate/formats')
    const mp3Info = info?.sources?.find(s => s.id === 'mp3')
    if (mp3Info?.pg_cmd) pgExportCmd.value = mp3Info.pg_cmd
  } catch {
    // Keep built-in fallback command when offline or unauthenticated in tests.
  }
})
</script>

<template>
  <div class="ym-migrate-center">
    <div class="ym-migrate-switcher">
      <button type="button" class="ym-source-pill" :class="{ 'is-active': sourceTab === 'mp3' }" @click="sourceTab = 'mp3'">
        <VIcon icon="mdi-movie-cog-outline" size="16" />
        <span>MoviePilot v3 无损导入</span>
      </button>
      <button type="button" class="ym-source-pill" :class="{ 'is-active': sourceTab === 'yolink' }" @click="sourceTab = 'yolink'">
        <VIcon icon="mdi-link-variant" size="16" />
        <span>YoLink 无损导入</span>
      </button>
      <button type="button" class="ym-source-pill" :class="{ 'is-active': sourceTab === 'muvyo' }" @click="sourceTab = 'muvyo'">
        <VIcon icon="mdi-swap-horizontal-bold" size="16" />
        <span>Muvyo 数据库 / 原地 STRM</span>
      </button>
    </div>

    <!-- MoviePilot v3 -->
    <div v-if="sourceTab === 'mp3'" class="ym-migrate-card">
      <div class="ym-migrate-head">
        <div class="ym-migrate-title">MoviePilot v3 全量无损迁移</div>
        <div class="ym-migrate-desc">
          幂等导入系统设定（自动提取 qB / Emby 凭据）、目录规则、二级分类、订阅、站点、自定义识别词与整理历史；不会用空字段覆盖既有配置。
        </div>
      </div>

      <VRow dense>
        <VCol cols="12" md="6">
          <VFileInput v-model="mp3DbFile" label="方式 A：SQLite user.db（直传只读解析）" accept=".db,.sqlite,.sqlite3" density="compact" prepend-icon="mdi-database-import-outline" show-size />
        </VCol>
        <VCol cols="12" md="6">
          <VFileInput v-model="mp3SnapFile" label="方式 B：PostgreSQL 导出快照 mp3_snapshot.json" accept=".json" density="compact" prepend-icon="mdi-code-json" show-size />
        </VCol>
        <VCol cols="12" md="6">
          <VFileInput v-model="mp3EnvFile" label="可选附带：app.env（重命名模板 / CookieCloud / LLM / TMDB）" accept=".env,text/plain" density="compact" prepend-icon="mdi-file-cog-outline" />
        </VCol>
        <VCol cols="12" md="6">
          <VFileInput v-model="mp3CatFile" label="可选附带：category.yaml（二级分类规则）" accept=".yaml,.yml" density="compact" prepend-icon="mdi-file-tree-outline" />
        </VCol>
      </VRow>

      <div class="ym-cmd-box mt-2 mb-4">
        <div class="d-flex justify-space-between align-center mb-1">
          <span class="ym-cmd-label">PostgreSQL 版 MP3 一键只读导出命令（在群晖 SSH 执行生成 mp3_snapshot.json）</span>
          <VBtn size="x-small" variant="tonal" prepend-icon="mdi-content-copy" @click="copyPgCommand">复制命令</VBtn>
        </div>
        <pre class="ym-cmd-pre">{{ pgExportCmd }}</pre>
      </div>

      <div class="d-flex flex-wrap gap-2">
        <VBtn variant="outlined" :loading="busy" prepend-icon="mdi-eye-outline" @click="runMP3(true)">先试运行预览</VBtn>
        <VBtn color="primary" variant="flat" :loading="busy" prepend-icon="mdi-import" @click="runMP3(false)">执行无损导入</VBtn>
      </div>
    </div>

    <!-- YoLink -->
    <div v-else-if="sourceTab === 'yolink'" class="ym-migrate-card">
      <div class="ym-migrate-head">
        <div class="ym-migrate-title">YoLink 100% 无损迁移（含加密凭据与播放签名密钥）</div>
        <div class="ym-migrate-desc">
          上传 YoLink 数据目录打包的 .zip / .tar.gz，或分别选择 strmlink.db + credentials.key + playback.key；开启密钥继承后既有 STRM 仅需改前缀即可直接 302 播放。
        </div>
      </div>

      <VRow dense>
        <VCol cols="12">
          <VFileInput v-model="ylArchiveFile" label="快捷方式：上传 YoLink data 目录压缩包（.zip / .tar.gz，自动识别 db 与 key）" accept=".zip,.tar.gz,.tgz" density="compact" prepend-icon="mdi-folder-zip-outline" show-size />
        </VCol>
        <VCol cols="12" md="4">
          <VFileInput v-model="ylDbFile" label="或单传：strmlink.db" accept=".db" density="compact" prepend-icon="mdi-database-outline" show-size />
        </VCol>
        <VCol cols="12" md="4">
          <VFileInput v-model="ylCredKeyFile" label="凭据密钥：credentials.key（32 字节）" accept=".key" density="compact" prepend-icon="mdi-key-outline" />
        </VCol>
        <VCol cols="12" md="4">
          <VFileInput v-model="ylPlayKeyFile" label="签名密钥：playback.key（可选，32 字节）" accept=".key" density="compact" prepend-icon="mdi-shield-key-outline" />
        </VCol>
      </VRow>

      <VSwitch
        v-model="ylInheritPlayKey"
        color="primary"
        density="compact"
        class="mb-3"
        label="继承 YoLink playback.key 并立即热切换（保持旧 STRM 播放签名无损有效）"
        hide-details
      />

      <div class="d-flex flex-wrap gap-2">
        <VBtn variant="outlined" :loading="busy" prepend-icon="mdi-eye-outline" @click="runYoLink(true)">先试运行预览</VBtn>
        <VBtn color="primary" variant="flat" :loading="busy" prepend-icon="mdi-import" @click="runYoLink(false)">执行无损导入</VBtn>
      </div>
    </div>

    <!-- Muvyo -->
    <div v-else class="d-flex flex-column gap-4">
      <div class="ym-migrate-card">
        <div class="ym-migrate-head">
          <div class="ym-migrate-title">步骤 1：Muvyo 数据库导入（115_files.db）</div>
          <div class="ym-migrate-desc">
            无损提取 115 / 移动云盘 / 夸克 / 阿里云盘账号骨架、STRM 目录规则与全量 strm_records + file_info 媒体索引（不破解设备绑定密文，导入后在「网盘账号」补填一次 Cookie/Token 即可接管）。
          </div>
        </div>
        <VFileInput v-model="mvDbFile" label="选择 Muvyo 数据库 115_files.db" accept=".db,.sqlite,.sqlite3" density="compact" prepend-icon="mdi-database-arrow-up-outline" show-size class="mb-3" />
        <div class="d-flex flex-wrap gap-2">
          <VBtn variant="outlined" :loading="busy" prepend-icon="mdi-eye-outline" @click="runMuvyoDB(true)">预览数据库可导入项</VBtn>
          <VBtn color="primary" variant="flat" :loading="busy" prepend-icon="mdi-import" @click="runMuvyoDB(false)">导入规则与索引</VBtn>
        </div>
      </div>

      <div class="ym-migrate-card">
        <div class="ym-migrate-head">
          <div class="ym-migrate-title">步骤 2：Muvyo 本地 .strm 原地无损转换</div>
          <div class="ym-migrate-desc">
            扫描现有 STRM 目录中的 Muvyo /redirect?storage=...&amp;path=... 链接，关联已导入索引后原地重写为 YOMUSE 签名 /play/{id}?k={sig} 302 链接（幂等跳过已转换文件）。
          </div>
        </div>
        <VTextField v-model="mvStrmDir" label="容器内本地 STRM 目录路径（如 /strm 或 /sata1/strm）" density="compact" class="mb-3" />
        <div class="d-flex flex-wrap gap-2">
          <VBtn variant="outlined" :loading="busy" prepend-icon="mdi-eye-outline" @click="runMuvyoInplace(true)">试运行扫描预览</VBtn>
          <VBtn color="primary" variant="flat" :loading="busy" prepend-icon="mdi-swap-horizontal" @click="runMuvyoInplace(false)">执行原地重写</VBtn>
        </div>
      </div>
    </div>

    <!-- Structured Report -->
    <div v-if="result" class="ym-migrate-report mt-4">
      <div class="d-flex align-center justify-space-between mb-3">
        <div class="ym-migrate-title">{{ result.title }}</div>
        <VChip size="x-small" :color="result.dryRun ? 'warning' : 'success'" variant="tonal">
          {{ result.dryRun ? 'DRY-RUN 预览（未写入）' : '已写入生效' }}
        </VChip>
      </div>

      <div class="ym-metric-grid">
        <div v-for="m in result.metrics" :key="m.label" class="ym-metric-tile">
          <div class="ym-metric-label">{{ m.label }}</div>
          <div class="ym-metric-val tabular-nums" :class="m.tone ? `is-${m.tone}` : ''">{{ m.value }}</div>
        </div>
      </div>

      <div v-if="result.pendingSecrets?.length" class="ym-report-note mt-3">
        待补填凭据账号：{{ result.pendingSecrets.join('、') }}
      </div>
      <div v-for="(line, idx) in result.extraLines ?? []" :key="`ex-${idx}`" class="ym-report-note mt-2">
        {{ line }}
      </div>
      <VAlert v-for="(warn, idx) in result.warnings" :key="`w-${idx}`" type="warning" variant="tonal" density="compact" class="mt-2">
        {{ warn }}
      </VAlert>
    </div>
  </div>
</template>

<style lang="scss" scoped>
.ym-migrate-center { display: flex; flex-direction: column; gap: 14px; }
.ym-migrate-switcher { display: flex; flex-wrap: wrap; gap: 8px; }
.ym-source-pill {
  display: inline-flex; align-items: center; gap: 7px; padding: 7px 14px;
  border: 1px solid var(--ym-border); border-radius: var(--ym-radius-ctrl, 10px);
  background: var(--ym-surface-2); color: var(--ym-ink-secondary);
  font-size: 13px; font-weight: 600; cursor: pointer;
  transition: border-color var(--ym-duration) var(--ym-ease), background var(--ym-duration) var(--ym-ease);

  &:hover { border-color: var(--ym-border-strong); color: var(--ym-ink); }
  &.is-active {
    border-color: var(--ym-primary); background: var(--ym-primary-soft); color: var(--ym-primary);
  }
}
.ym-migrate-card,
.ym-migrate-report {
  padding: 18px; border: 1px solid var(--ym-border); border-radius: var(--ym-radius-card, 14px);
  background: var(--ym-surface-2);
}
.ym-migrate-head { margin-block-end: 14px; }
.ym-migrate-title { color: var(--ym-ink); font-size: 14.5px; font-weight: 700; }
.ym-migrate-desc { margin-block-start: 4px; color: var(--ym-ink-muted); font-size: 12.5px; line-height: 1.5; }
.ym-cmd-box {
  padding: 10px 12px; border: 1px solid var(--ym-border); border-radius: 10px; background: var(--ym-bg);
}
.ym-cmd-label { color: var(--ym-ink-muted); font-size: 11.5px; font-weight: 600; }
.ym-cmd-pre {
  margin: 0; overflow-x: auto; color: var(--ym-ink-secondary);
  font-family: var(--font-mono); font-size: 11px; line-height: 1.45; white-space: pre-wrap; word-break: break-all;
}
.ym-metric-grid {
  display: grid; grid-template-columns: repeat(auto-fit, minmax(120px, 1fr)); gap: 10px;
}
.ym-metric-tile {
  padding: 10px 12px; border: 1px solid var(--ym-border); border-radius: 10px; background: var(--ym-surface);
}
.ym-metric-label { color: var(--ym-ink-muted); font-size: 11.5px; }
.ym-metric-val {
  margin-block-start: 3px; color: var(--ym-ink); font-family: var(--font-mono); font-size: 18px; font-weight: 700;
  &.is-primary { color: var(--ym-primary); }
  &.is-success { color: var(--ym-success); }
  &.is-warning { color: var(--ym-warning); }
}
.ym-report-note { color: var(--ym-ink-secondary); font-family: var(--font-mono); font-size: 12px; }
</style>
