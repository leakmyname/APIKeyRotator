<template>
  <div class="cb-page">
    <!-- 顶部：标题 + 说明 + 新增按钮 -->
    <div class="page-head">
      <div>
        <h1>{{ $t('cloudbase.title') }}</h1>
        <p class="sub">{{ $t('cloudbase.subtitle') }}</p>
      </div>
      <div class="head-actions">
        <el-button :loading="loading" @click="fetchAccounts">{{ $t('cloudbase.refreshList') }}</el-button>
        <el-button type="primary" @click="openCreate">{{ $t('cloudbase.addAccount') }}</el-button>
      </div>
    </div>

    <!-- 用量提示 -->
    <el-alert
      type="info"
      :closable="false"
      show-icon
      class="mb-16"
    >
      <template #title>
        {{ $t('cloudbase.usageTitle') }}
      </template>
      <div class="usage-box">
        <div class="usage-row">
          <span class="label">{{ $t('cloudbase.endpoint') }}</span>
          <code class="value">{{ proxyBase }}/cb/v1</code>
          <el-button size="small" text type="primary" @click="copy(proxyBase + '/cb/v1')">{{ $t('cloudbase.copy') }}</el-button>
        </div>
        <div class="usage-row">
          <span class="label">{{ $t('cloudbase.auth') }}</span>
          <code class="value">Authorization: Bearer &lt;PROXY_KEY&gt;</code>
        </div>
        <div class="usage-row">
          <span class="label">{{ $t('cloudbase.example') }}</span>
          <code class="value code-block">curl {{ proxyBase }}/cb/v1/chat/completions \
  -H "Authorization: Bearer $PROXY_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"hy4-flash","messages":[{"role":"user","content":"你好"}],"stream":true}'</code>
        </div>
      </div>
    </el-alert>

    <!-- 账号表格 -->
    <el-card shadow="never">
      <el-table :data="accounts" v-loading="loading" row-key="id" style="width: 100%">
        <el-table-column prop="id" label="ID" width="60" />

        <el-table-column prop="remark" :label="$t('cloudbase.col.remark')" min-width="150">
          <template #default="{ row }">
            <div class="remark-cell">
              <span class="remark-text">{{ row.remark }}</span>
              <el-tag v-if="!row.has_cookie" type="danger" size="small">{{ $t('cloudbase.noCookie') }}</el-tag>
            </div>
          </template>
        </el-table-column>

        <el-table-column prop="env_id" :label="$t('cloudbase.col.envId')" min-width="210">
          <template #default="{ row }">
            <el-tooltip :content="row.base_url" placement="top">
              <span class="mono">{{ row.env_id }}</span>
            </el-tooltip>
          </template>
        </el-table-column>

        <el-table-column :label="$t('cloudbase.col.token')" width="170">
          <template #default="{ row }">
            <div v-if="row.token_expires_at">
              <el-tag :type="tokenTagType(row)" size="small">{{ tokenText(row) }}</el-tag>
              <div class="tiny">{{ $t('cloudbase.source') }}: {{ row.last_token_source || '-' }}</div>
            </div>
            <el-tag v-else type="info" size="small">{{ $t('cloudbase.noToken') }}</el-tag>
          </template>
        </el-table-column>

        <el-table-column :label="$t('cloudbase.col.stats')" width="130">
          <template #default="{ row }">
            <span class="ok-num">{{ row.success_count }}</span>
            <span class="sep">/</span>
            <span class="fail-num">{{ row.fail_count }}</span>
            <div class="tiny">{{ $t('cloudbase.successFail') }}</div>
          </template>
        </el-table-column>

        <el-table-column :label="$t('cloudbase.col.state')" width="150">
          <template #default="{ row }">
            <el-tag :type="stateTagType(row)" size="small">{{ stateText(row) }}</el-tag>
            <div v-if="row.last_error" class="tiny err" :title="row.last_error">{{ row.last_error }}</div>
          </template>
        </el-table-column>

        <el-table-column :label="$t('cloudbase.col.enabled')" width="80">
          <template #default="{ row }">
            <el-switch
              :model-value="row.is_active"
              :loading="row._switching"
              @change="handleToggle(row)"
            />
          </template>
        </el-table-column>

        <el-table-column :label="$t('cloudbase.col.actions')" width="260" fixed="right">
          <template #default="{ row }">
            <div class="row-actions">
              <el-button size="small" type="success" plain :loading="row._testing" @click="handleTest(row)">
                {{ $t('cloudbase.test') }}
              </el-button>
              <el-button size="small" plain :loading="row._refreshing" @click="handleRefreshToken(row)">
                {{ $t('cloudbase.refreshToken') }}
              </el-button>
              <el-button size="small" plain @click="openEdit(row)">{{ $t('cloudbase.edit') }}</el-button>
              <el-button size="small" type="danger" plain @click="handleDelete(row)">{{ $t('cloudbase.delete') }}</el-button>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <el-empty :description="$t('cloudbase.empty')">
            <el-button type="primary" @click="openCreate">{{ $t('cloudbase.addAccount') }}</el-button>
          </el-empty>
        </template>
      </el-table>
    </el-card>

    <!-- 新增 / 编辑对话框 -->
    <el-dialog
      v-model="dialogVisible"
      :title="isEdit ? $t('cloudbase.editTitle') : $t('cloudbase.addTitle')"
      width="720px"
      destroy-on-close
      @close="resetForm"
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-position="top">
        <el-form-item :label="$t('cloudbase.form.remark')" prop="remark">
          <el-input v-model="form.remark" :placeholder="$t('cloudbase.form.remarkPlaceholder')" maxlength="100" show-word-limit />
        </el-form-item>

        <el-form-item :label="$t('cloudbase.form.envId')" prop="env_id">
          <el-input v-model="form.env_id" placeholder="例如 miniappai-d2g5772h7f11b907a" />
          <div class="hint">{{ $t('cloudbase.form.envIdHint') }}</div>
        </el-form-item>

        <el-form-item :label="$t('cloudbase.form.baseUrl')" prop="base_url">
          <el-input v-model="form.base_url" placeholder="https://<env_id>.api.tcloudbasegateway.com/v1/ai/cloudbase" />
          <div class="hint">{{ $t('cloudbase.form.baseUrlHint') }}</div>
        </el-form-item>

        <el-form-item :label="$t('cloudbase.form.cookie')" prop="cookie">
          <el-input
            v-model="form.cookie"
            type="textarea"
            :rows="4"
            :placeholder="$t('cloudbase.form.cookiePlaceholder')"
          />
          <div class="hint">{{ $t('cloudbase.form.cookieHint') }}</div>
        </el-form-item>

        <el-form-item :label="$t('cloudbase.form.headers')">
          <div class="headers-editor">
            <div v-for="(item, idx) in headerList" :key="idx" class="header-row">
              <el-input v-model="item.key" placeholder="User-Agent" class="hk" />
              <el-input v-model="item.value" placeholder="值" class="hv" />
              <el-button type="danger" plain @click="removeHeader(idx)">×</el-button>
            </div>
            <div class="header-btns">
              <el-button size="small" @click="addHeader">{{ $t('cloudbase.form.addHeader') }}</el-button>
              <el-button size="small" @click="resetHeadersToDefault">{{ $t('cloudbase.form.useDefaultHeaders') }}</el-button>
            </div>
          </div>
          <div class="hint">{{ $t('cloudbase.form.headersHint') }}</div>
        </el-form-item>

        <el-form-item :label="$t('cloudbase.form.enabled')">
          <el-switch v-model="form.is_active" />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="dialogVisible = false">{{ $t('cloudbase.cancel') }}</el-button>
        <el-button type="primary" :loading="saving" @click="submitForm">
          {{ isEdit ? $t('cloudbase.save') : $t('cloudbase.create') }}
        </el-button>
      </template>
    </el-dialog>

    <!-- 测试结果对话框 -->
    <el-dialog v-model="testVisible" :title="$t('cloudbase.testResult')" width="680px">
      <div v-if="testResult">
        <el-result
          :icon="testResult.ok ? 'success' : 'error'"
          :title="testResult.ok ? $t('cloudbase.testOk') : $t('cloudbase.testFail')"
          :sub-title="testResult.ok ? `${$t('cloudbase.model')}: ${testResult.model}` : testResult.error"
        />
        <div v-if="testResult.text" class="test-output">
          <div class="label">{{ $t('cloudbase.reply') }}</div>
          <div class="content">{{ testResult.text }}</div>
        </div>
        <div v-if="testResult.usage" class="test-output">
          <div class="label">{{ $t('cloudbase.usage') }}</div>
          <div class="content mono">total {{ testResult.usage.total_tokens }} (in {{ testResult.usage.prompt_tokens }} / out {{ testResult.usage.completion_tokens }})</div>
        </div>
      </div>
      <template #footer>
        <el-button type="primary" @click="testVisible = false">{{ $t('cloudbase.close') }}</el-button>
      </template>
    </el-dialog>

    <!-- 刷新 token 结果对话框 -->
    <el-dialog v-model="refreshVisible" :title="$t('cloudbase.refreshResult')" width="620px">
      <div v-if="refreshResult">
        <el-result icon="success" :title="$t('cloudbase.refreshOk')" :sub-title="`${$t('cloudbase.source')}: ${refreshResult.source}`" />
        <el-descriptions :column="1" border size="small">
          <el-descriptions-item :label="$t('cloudbase.expiresAt')">{{ refreshResult.token_expires_at }}</el-descriptions-item>
          <el-descriptions-item label="client_type">{{ refreshResult.claims?.client_type }}</el-descriptions-item>
          <el-descriptions-item label="meta.source">{{ refreshResult.claims?.meta?.source }}</el-descriptions-item>
          <el-descriptions-item label="scope">{{ refreshResult.claims?.scope }}</el-descriptions-item>
        </el-descriptions>
      </div>
      <template #footer>
        <el-button type="primary" @click="refreshVisible = false">{{ $t('cloudbase.close') }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, reactive, onMounted, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  listCloudBaseAccounts,
  createCloudBaseAccount,
  updateCloudBaseAccount,
  deleteCloudBaseAccount,
  refreshCloudBaseToken,
  testCloudBaseAccount,
  getDefaultHeaders,
  errText
} from '../api/cloudbase'

const { t } = useI18n()

const accounts = ref([])
const loading = ref(false)
const proxyBase = ref(window.location.origin)

// 默认伪装头（从后端取）
const defaultHeaders = ref({
  'User-Agent': 'adapter-node/@cloudbase/js-sdk/3.11.4',
  'X-SDK-Version': '@cloudbase/js-sdk/3.11.4',
  'X-TCB-Source': ',tencentcloud'
})

// 表单
const dialogVisible = ref(false)
const isEdit = ref(false)
const editingId = ref(null)
const saving = ref(false)
const formRef = ref(null)

const form = reactive({
  remark: '',
  env_id: '',
  base_url: '',
  cookie: '',
  is_active: true
})

const headerList = ref([])

const rules = computed(() => ({
  remark: [{ required: true, message: t('cloudbase.form.remarkRequired'), trigger: 'blur' }],
  env_id: [{ required: true, message: t('cloudbase.form.envIdRequired'), trigger: 'blur' }],
  base_url: [
    {
      validator: (rule, value, callback) => {
        if (!value) return callback()
        if (!/^https?:\/\//.test(value)) return callback(new Error(t('cloudbase.form.urlInvalid')))
        callback()
      },
      trigger: 'blur'
    }
  ]
}))

// 测试 / 刷新结果
const testVisible = ref(false)
const testResult = ref(null)
const refreshVisible = ref(false)
const refreshResult = ref(null)

// --- 方法 ---

const fetchAccounts = async () => {
  loading.value = true
  try {
    const { data } = await listCloudBaseAccounts()
    accounts.value = (data || []).map((a) => ({ ...a, _testing: false, _refreshing: false, _switching: false }))
  } catch (e) {
    ElMessage.error(errText(e, t('cloudbase.loadFailed')))
  } finally {
    loading.value = false
  }
}

const loadDefaultHeaders = async () => {
  try {
    const { data } = await getDefaultHeaders()
    defaultHeaders.value = data
  } catch (e) {
    // 拿不到就用内置的默认值
  }
}

const headersFromObject = (obj) => Object.entries(obj || {}).map(([key, value]) => ({ key, value }))
const headersToObject = (list) => {
  const out = {}
  for (const { key, value } of list) {
    if (key && key.trim()) out[key.trim()] = value
  }
  return out
}

// 是否已经和默认伪装头一模一样（一样就存空，后端会直接用默认值）
const isSameAsDefault = (obj) => {
  const def = defaultHeaders.value || {}
  const keys = Object.keys(obj)
  const defKeys = Object.keys(def)
  if (keys.length !== defKeys.length) return false
  return keys.every((k) => def[k] === obj[k])
}

const addHeader = () => headerList.value.push({ key: '', value: '' })
const removeHeader = (idx) => headerList.value.splice(idx, 1)
const resetHeadersToDefault = () => {
  headerList.value = headersFromObject(defaultHeaders.value)
  ElMessage.info(t('cloudbase.form.defaultHeadersApplied'))
}

const openCreate = () => {
  isEdit.value = false
  editingId.value = null
  Object.assign(form, { remark: '', env_id: '', base_url: '', cookie: '', is_active: true })
  headerList.value = headersFromObject(defaultHeaders.value)
  dialogVisible.value = true
}

const openEdit = (row) => {
  isEdit.value = true
  editingId.value = row.id
  Object.assign(form, {
    remark: row.remark,
    env_id: row.env_id,
    base_url: row.base_url,
    cookie: '', // 不回显 cookie，留空表示不改
    is_active: row.is_active
  })
  headerList.value = headersFromObject(row.headers || {})
  dialogVisible.value = true
}

const resetForm = () => {
  if (formRef.value) formRef.value.clearValidate()
}

const submitForm = async () => {
  const valid = await formRef.value.validate().catch(() => false)
  if (!valid) return

  saving.value = true
  try {
    const headers = headersToObject(headerList.value)
    const payload = {
      remark: form.remark,
      env_id: form.env_id,
      base_url: form.base_url,
      // 和默认一样就存 "{}"，后端会直接用默认伪装头
      custom_headers: isSameAsDefault(headers) ? '{}' : JSON.stringify(headers),
      is_active: form.is_active
    }
    if (form.cookie.trim()) payload.cookie = form.cookie.trim()

    if (isEdit.value) {
      await updateCloudBaseAccount(editingId.value, payload)
      ElMessage.success(t('cloudbase.updateSuccess'))
    } else {
      if (!form.cookie.trim()) {
        ElMessage.warning(t('cloudbase.form.cookieRequired'))
        saving.value = false
        return
      }
      await createCloudBaseAccount(payload)
      ElMessage.success(t('cloudbase.createSuccess'))
    }
    dialogVisible.value = false
    await fetchAccounts()
  } catch (e) {
    ElMessage.error(errText(e, t('cloudbase.saveFailed')))
  } finally {
    saving.value = false
  }
}

const handleToggle = async (row) => {
  row._switching = true
  try {
    await updateCloudBaseAccount(row.id, { is_active: !row.is_active })
    row.is_active = !row.is_active
    ElMessage.success(row.is_active ? t('cloudbase.enabled') : t('cloudbase.disabled'))
  } catch (e) {
    ElMessage.error(errText(e, t('cloudbase.toggleFailed')))
  } finally {
    row._switching = false
  }
}

const handleDelete = async (row) => {
  try {
    await ElMessageBox.confirm(t('cloudbase.deleteConfirm', { name: row.remark }), t('cloudbase.delete'), {
      type: 'warning',
      confirmButtonText: t('cloudbase.delete'),
      cancelButtonText: t('cloudbase.cancel')
    })
  } catch {
    return
  }
  try {
    await deleteCloudBaseAccount(row.id)
    ElMessage.success(t('cloudbase.deleteSuccess'))
    await fetchAccounts()
  } catch (e) {
    ElMessage.error(errText(e, t('cloudbase.deleteFailed')))
  }
}

const handleRefreshToken = async (row) => {
  row._refreshing = true
  try {
    const { data } = await refreshCloudBaseToken(row.id)
    refreshResult.value = data
    refreshVisible.value = true
    ElMessage.success(t('cloudbase.refreshOk'))
    await fetchAccounts()
  } catch (e) {
    ElMessage.error(errText(e, t('cloudbase.refreshFailed')))
    await fetchAccounts()
  } finally {
    row._refreshing = false
  }
}

const handleTest = async (row) => {
  row._testing = true
  try {
    const { data } = await testCloudBaseAccount(row.id, { model: 'hy4-flash', prompt: '说 ok' })
    const msg = data?.response?.choices?.[0]?.message
    testResult.value = {
      ok: true,
      model: data?.response?.model || 'hy4-flash',
      text: msg?.content || '',
      usage: data?.response?.usage
    }
    testVisible.value = true
    ElMessage.success(t('cloudbase.testOk'))
  } catch (e) {
    testResult.value = {
      ok: false,
      error: errText(e, t('cloudbase.testFailed')),
      model: ''
    }
    testVisible.value = true
    ElMessage.error(t('cloudbase.testFailed'))
  } finally {
    row._testing = false
    await fetchAccounts()
  }
}

const copy = async (text) => {
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success(t('cloudbase.copied'))
  } catch {
    ElMessage.error(t('cloudbase.copyFailed'))
  }
}

// --- 展示用的小工具 ---

const minutesLeft = (row) => {
  if (!row.token_expires_at) return null
  return Math.round((new Date(row.token_expires_at).getTime() - Date.now()) / 60000)
}

const tokenText = (row) => {
  const m = minutesLeft(row)
  if (m === null) return t('cloudbase.noToken')
  if (m <= 0) return t('cloudbase.tokenExpired')
  return t('cloudbase.tokenValid', { min: m })
}

const tokenTagType = (row) => {
  const m = minutesLeft(row)
  if (m === null) return 'info'
  if (m <= 0) return 'danger'
  if (m < 30) return 'warning'
  return 'success'
}

const inCooldown = (row) => row.cooldown_until && new Date(row.cooldown_until).getTime() > Date.now()

const stateText = (row) => {
  if (!row.is_active) return t('cloudbase.stateDisabled')
  if (inCooldown(row)) return t('cloudbase.stateCooldown')
  if (row.fail_count > 0 && row.last_error) return t('cloudbase.stateFailed')
  return t('cloudbase.stateOk')
}

const stateTagType = (row) => {
  if (!row.is_active) return 'info'
  if (inCooldown(row)) return 'warning'
  if (row.fail_count > 0 && row.last_error) return 'danger'
  return 'success'
}

onMounted(async () => {
  await loadDefaultHeaders()
  await fetchAccounts()
})
</script>

<style scoped>
.cb-page {
  padding: 4px;
}
.page-head {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  margin-bottom: 16px;
  gap: 16px;
}
.page-head h1 {
  margin: 0 0 4px;
  font-size: 20px;
  font-weight: 600;
}
.sub {
  margin: 0;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.head-actions {
  display: flex;
  gap: 8px;
  flex-shrink: 0;
}
.mb-16 {
  margin-bottom: 16px;
}
.usage-box {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 6px;
}
.usage-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.usage-row .label {
  min-width: 64px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.usage-row .value {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  background: var(--el-fill-color-light);
  padding: 2px 6px;
  border-radius: 4px;
}
.code-block {
  white-space: pre-wrap;
  word-break: break-all;
  line-height: 1.5;
}
.remark-cell {
  display: flex;
  align-items: center;
  gap: 6px;
}
.remark-text {
  font-weight: 500;
}
.mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
}
.tiny {
  font-size: 11px;
  color: var(--el-text-color-secondary);
  margin-top: 2px;
}
.tiny.err {
  color: var(--el-color-danger);
  max-width: 140px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.ok-num {
  color: var(--el-color-success);
  font-weight: 600;
}
.fail-num {
  color: var(--el-color-danger);
  font-weight: 600;
}
.sep {
  margin: 0 3px;
  color: var(--el-text-color-placeholder);
}
.row-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.row-actions .el-button {
  margin-left: 0 !important;
}
.hint {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-top: 4px;
  line-height: 1.5;
}
.headers-editor {
  width: 100%;
}
.header-row {
  display: flex;
  gap: 8px;
  margin-bottom: 8px;
}
.header-row .hk {
  width: 180px;
  flex-shrink: 0;
}
.header-row .hv {
  flex: 1;
}
.header-btns {
  display: flex;
  gap: 8px;
}
.test-output {
  margin-top: 12px;
}
.test-output .label {
  font-size: 12px;
  color: var(--el-text-color-secondary);
  margin-bottom: 4px;
}
.test-output .content {
  background: var(--el-fill-color-light);
  padding: 8px 10px;
  border-radius: 4px;
  font-size: 13px;
  max-height: 200px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
}
</style>
