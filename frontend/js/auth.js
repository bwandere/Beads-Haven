const CUSTOMER_TOKEN_KEY = 'beads_haven_customer_token';
const CUSTOMER_USER_KEY = 'beads_haven_customer';
const PENDING_ACTION_KEY = 'beads_haven_pending_action';

export function getCustomerToken() {
  return localStorage.getItem(CUSTOMER_TOKEN_KEY) || '';
}

export function getCustomer() {
  try {
    const raw = localStorage.getItem(CUSTOMER_USER_KEY);
    return raw ? JSON.parse(raw) : null;
  } catch {
    return null;
  }
}

export function isCustomerLoggedIn() {
  return !!getCustomerToken();
}

export function setCustomerSession(authResponse) {
  if (authResponse?.token) localStorage.setItem(CUSTOMER_TOKEN_KEY, authResponse.token);
  const user = {
    id: authResponse?.id,
    name: authResponse?.name || '',
    email: authResponse?.email || '',
    role: authResponse?.role || 'user',
  };
  localStorage.setItem(CUSTOMER_USER_KEY, JSON.stringify(user));
  window.dispatchEvent(new CustomEvent('auth:changed', { detail: user }));
  return user;
}

export function clearCustomerSession() {
  localStorage.removeItem(CUSTOMER_TOKEN_KEY);
  localStorage.removeItem(CUSTOMER_USER_KEY);
  window.dispatchEvent(new CustomEvent('auth:changed', { detail: null }));
}

export function setPendingAction(action) {
  sessionStorage.setItem(PENDING_ACTION_KEY, JSON.stringify(action));
}

export function consumePendingAction() {
  try {
    const raw = sessionStorage.getItem(PENDING_ACTION_KEY);
    if (!raw) return null;
    sessionStorage.removeItem(PENDING_ACTION_KEY);
    return JSON.parse(raw);
  } catch {
    sessionStorage.removeItem(PENDING_ACTION_KEY);
    return null;
  }
}

export function peekPendingAction() {
  try {
    const raw = sessionStorage.getItem(PENDING_ACTION_KEY);
    return raw ? JSON.parse(raw) : null;
  } catch {
    return null;
  }
}

export function authHeaders() {
  const token = getCustomerToken();
  return token ? { Authorization: `Bearer ${token}` } : {};
}
