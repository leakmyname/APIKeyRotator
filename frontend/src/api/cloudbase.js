import axios from 'axios'
import { ElMessage } from 'element-plus'

const apiClient = axios.create({
  baseURL: '/admin',
  headers: { 'Content-Type': 'application/json' }
})

const errText = (error, fallback) => {
  if (error?.response?.data?.error) return error.response.data.error
  if (error?.response?.data?.detail) return error.response.data.detail
  return fallback
}

// 默认伪装头
export const getDefaultHeaders = () => apiClient.get('/cloudbase/default-headers')

// 账号列表
export const listCloudBaseAccounts = () => apiClient.get('/cloudbase/accounts')

// 新增账号
export const createCloudBaseAccount = (data) => apiClient.post('/cloudbase/accounts', data)

// 修改账号
export const updateCloudBaseAccount = (id, data) => apiClient.put(`/cloudbase/accounts/${id}`, data)

// 删除账号
export const deleteCloudBaseAccount = (id) => apiClient.delete(`/cloudbase/accounts/${id}`)

// 刷新 token
export const refreshCloudBaseToken = (id) => apiClient.post(`/cloudbase/accounts/${id}/refresh`)

// 实测调用一次
export const testCloudBaseAccount = (id, data) => apiClient.post(`/cloudbase/accounts/${id}/test`, data)

export { errText }
