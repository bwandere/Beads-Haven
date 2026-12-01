/**
 * Beads Haven - API Layer
 * Connects to Go backend with storefront fallback to /products.json.
 * Admin methods connect strictly to Go backend API (never fallback).
 */

const API_BASE = (window.__BEADS_HAVEN_API_BASE__ || window.localStorage.getItem('beads_haven_api_base') || '/api').replace(/\/$/, '');
const assetBase = API_BASE.endsWith('/api') ? API_BASE.slice(0, -4) : '';

function normalizeProduct(p) {
  if (!p) return p;
  if (Array.isArray(p.images)) p.images = p.images.map(resolveAssetUrl);
  if (Array.isArray(p.image_items)) p.image_items = p.image_items.map(i => ({...i, url: resolveAssetUrl(i.url)}));
  return p;
}
function normalizeProducts(data) { return Array.isArray(data) ? data.map(normalizeProduct) : data; }
export function resolveAssetUrl(url) {
  if (!url) return url;
  if (/^https?:\/\//i.test(url) || url.startsWith('data:')) return url;
  if (assetBase && url.startsWith('/assets/')) return assetBase + url;
  return url;
}
const ADMIN_TOKEN_KEY = 'beads_haven_admin_token';
const CUSTOMER_TOKEN_KEY = 'beads_haven_customer_token';

function handleAuthFailure(status, scope = 'admin') {
  if (status !== 401 && status !== 403) return;
  if (scope === 'admin') {
    localStorage.removeItem(ADMIN_TOKEN_KEY);
    window.dispatchEvent(new CustomEvent('auth:expired'));
  } else {
    localStorage.removeItem(CUSTOMER_TOKEN_KEY);
    localStorage.removeItem('beads_haven_customer');
    window.dispatchEvent(new CustomEvent('customer:auth:expired'));
  }
}

export async function fetchProducts(filters = {}) {
  try {
    const params = new URLSearchParams();
    if (filters.brand) params.append('brand', filters.brand);
    if (filters.category) params.append('category', filters.category);
    if (filters.type) params.append('type', filters.type);
    if (filters.size) params.append('size', filters.size);
    if (filters.price) params.append('price', filters.price);
    if (filters.sort) params.append('sort', filters.sort);
    if (filters.search) params.append('search', filters.search);

    const res = await fetch(`${API_BASE}/products?${params.toString()}`);
    if (res.ok) {
      return normalizeProducts(await res.json());
    }
    throw new Error(`API error: ${res.status}`);
  } catch (err) {
    // Storefront fallback to local mock data
    console.info('Using local products.json mock fallback:', err.message);
    const mockRes = await fetch('/products.json');
    let products = await mockRes.json();

    // Apply client-side filters on mock data
    if (filters.type) {
      products = products.filter(p => p.type === filters.type);
    }
    if (filters.category && filters.category !== 'All') {
      products = products.filter(p => p.category.toLowerCase() === filters.category.toLowerCase());
    }
    if (filters.brand) {
      products = products.filter(p => p.brand.toLowerCase() === filters.brand.toLowerCase());
    }
    if (filters.size) {
      products = products.filter(p => p.sizes && p.sizes.includes(filters.size));
    }
    if (filters.price) {
      const maxP = parseFloat(filters.price);
      products = products.filter(p => p.price <= maxP);
    }
    if (filters.search) {
      const q = filters.search.toLowerCase();
      products = products.filter(p => (p.name && p.name.toLowerCase().includes(q)) || (p.description && p.description.toLowerCase().includes(q)));
    }

    if (filters.sort === 'price-asc') {
      products.sort((a, b) => a.price - b.price);
    } else if (filters.sort === 'price-desc') {
      products.sort((a, b) => b.price - a.price);
    } else if (filters.sort === 'rating') {
      products.sort((a, b) => b.rating - a.rating);
    }

    return products;
  }
}

export async function fetchProductById(id) {
  try {
    const res = await fetch(`${API_BASE}/products/${id}`);
    if (res.ok) {
      return normalizeProduct(await res.json());
    }
    throw new Error(`API error: ${res.status}`);
  } catch (err) {
    const mockRes = await fetch('/products.json');
    const products = normalizeProducts(await mockRes.json());
    return products.find(p => p.id === id) || null;
  }
}

export async function createOrder(orderPayload, token) {
  const res = await fetch(`${API_BASE}/orders`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    body: JSON.stringify(orderPayload)
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'customer');
    throw new Error(errData.error || `Failed to create order: ${res.status}`);
  }
  return await res.json();
}

export async function fetchOrderById(id, token) {
  const res = await fetch(`${API_BASE}/orders/${id}`, { headers: token ? { Authorization: `Bearer ${token}` } : {} });
  if (!res.ok) {
    handleAuthFailure(res.status, 'customer');
    throw new Error('Order not found');
  }
  return await res.json();
}

export async function fetchMyOrders(token) {
  const res = await fetch(`${API_BASE}/orders/mine`, { headers: { Authorization: `Bearer ${token}` } });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'customer');
    const err = new Error(errData.error || 'Failed to fetch orders');
    err.status = res.status;
    throw err;
  }
  return await res.json();
}

export async function fetchApprovedReviews() {
  const res = await fetch(`${API_BASE}/reviews`);
  if (!res.ok) throw new Error('Failed to fetch reviews');
  return await res.json();
}

export async function submitProductReview(productId, payload, token) {
  const isForm = payload instanceof FormData;
  const res = await fetch(`${API_BASE}/products/${productId}/reviews`, {
    method: 'POST',
    headers: { ...(isForm ? {} : { 'Content-Type': 'application/json' }), Authorization: `Bearer ${token}` },
    body: isForm ? payload : JSON.stringify(payload)
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'customer');
    throw new Error(errData.error || 'Failed to submit review');
  }
  return await res.json();
}

export async function submitReview(payload, token) {
  const isForm = payload instanceof FormData;
  const res = await fetch(`${API_BASE}/reviews`, {
    method: 'POST',
    headers: { ...(isForm ? {} : { 'Content-Type': 'application/json' }), Authorization: `Bearer ${token}` },
    body: isForm ? payload : JSON.stringify(payload)
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'customer');
    throw new Error(errData.error || 'Failed to submit review');
  }
  return await res.json();
}

export async function submitContactMessage(payload) {
  const isForm = payload instanceof FormData;
  const res = await fetch(`${API_BASE}/contact`, {
    method: 'POST',
    headers: isForm ? {} : { 'Content-Type': 'application/json' },
    body: isForm ? payload : JSON.stringify(payload)
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    throw new Error(errData.error || 'Failed to send message');
  }
  return await res.json();
}

export async function adminFetchContactMessages(token) {
  const res = await fetch(`${API_BASE}/admin/contact-messages`, { headers: { Authorization: `Bearer ${token}` } });
  if (!res.ok) { handleAuthFailure(res.status, 'admin'); throw new Error('Failed to fetch messages'); }
  return await res.json();
}

export async function adminDeleteContactMessage(id, token) {
  const res = await fetch(`${API_BASE}/admin/contact-messages/${id}`, { method: 'DELETE', headers: { Authorization: `Bearer ${token}` } });
  if (!res.ok) { handleAuthFailure(res.status, 'admin'); throw new Error('Failed to delete message'); }
  return await res.json();
}

export async function adminFetchReviews(token) {
  const res = await fetch(`${API_BASE}/admin/reviews`, { headers: { Authorization: `Bearer ${token}` } });
  if (!res.ok) { handleAuthFailure(res.status, 'admin'); throw new Error('Failed to fetch reviews'); }
  return await res.json();
}

export async function adminModerateReview(id, action, token) {
  const method = action === 'delete' ? 'DELETE' : 'PUT';
  const path = action === 'delete' ? `/api/admin/reviews/${id}` : `/api/admin/reviews/${id}/${action}`;
  const res = await fetch(path, { method, headers: { Authorization: `Bearer ${token}` } });
  if (!res.ok) { handleAuthFailure(res.status, 'admin'); throw new Error('Review moderation failed'); }
  return await res.json();
}

export async function loginUser(email, password) {
  const res = await fetch(`${API_BASE}/auth/login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email, password })
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    throw new Error(errData.error || 'Login failed');
  }
  return await res.json();
}

export async function registerUser(name, email, password) {
  const res = await fetch(`${API_BASE}/auth/register`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name, email, password })
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    throw new Error(errData.error || 'Registration failed');
  }
  return await res.json();
}

export async function fetchMe(token) {
  const res = await fetch(`${API_BASE}/auth/me`, {
    headers: { Authorization: `Bearer ${token}` }
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    const error = new Error(errData.error || 'Failed to load account');
    error.status = res.status;
    throw error;
  }
  return await res.json();
}

/* ==========================================================================
   Admin API (Strict - No products.json fallback)
   ========================================================================== */

export async function verifyAdminSession(token) {
  const res = await fetch(`${API_BASE}/admin/session`, {
    headers: { Authorization: `Bearer ${token}` }
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    const error = new Error(errData.error || `Session validation failed: ${res.status}`);
    error.status = res.status;
    throw error;
  }
  return await res.json();
}

export async function adminFetchProducts(token) {
  const headers = {};
  if (token) headers['Authorization'] = `Bearer ${token}`;

  const res = await fetch(`${API_BASE}/products`, { headers });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'admin');
    throw new Error(errData.error || `Failed to fetch products: ${res.status}`);
  }
  return normalizeProducts(await res.json());
}

export async function createAdminProduct(productData, token) {
  const headers = { 'Content-Type': 'application/json' };
  if (token) headers['Authorization'] = `Bearer ${token}`;

  const res = await fetch(`${API_BASE}/admin/products`, {
    method: 'POST',
    headers,
    body: JSON.stringify(productData)
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'admin');
    throw new Error(errData.error || 'Failed to create product');
  }
  return normalizeProduct(await res.json());
}

export async function updateAdminProduct(productId, productData, token) {
  const headers = { 'Content-Type': 'application/json' };
  if (token) headers['Authorization'] = `Bearer ${token}`;

  const res = await fetch(`${API_BASE}/admin/products/${productId}`, {
    method: 'PUT',
    headers,
    body: JSON.stringify(productData)
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'admin');
    throw new Error(errData.error || 'Failed to update product');
  }
  return normalizeProduct(await res.json());
}

export async function deleteProduct(productId, token) {
  const headers = {};
  if (token) headers['Authorization'] = `Bearer ${token}`;

  const res = await fetch(`${API_BASE}/admin/products/${productId}`, {
    method: 'DELETE',
    headers
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'admin');
    throw new Error(errData.error || 'Failed to delete product');
  }
  return (await res.json()).map ? (await (async()=>{const r=await res.clone?.(); return null})(), null) : await res.json();
}(productId, files, token) {
  if (!files) return [];
  const fileArray = files instanceof File ? [files] : Array.from(files);
  if (fileArray.length === 0) return [];

  const formData = new FormData();
  for (let i = 0; i < fileArray.length; i++) {
    formData.append('images', fileArray[i]);
  }

  const headers = {};
  if (token) headers['Authorization'] = `Bearer ${token}`;

  const res = await fetch(`${API_BASE}/admin/products/${productId}/images`, {
    method: 'POST',
    headers,
    body: formData
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'admin');
    throw new Error(errData.error || 'Image upload failed');
  }
  return await res.json();
}

export async function deleteProductImage(productId, imageId, token) {
  const headers = {};
  if (token) headers['Authorization'] = `Bearer ${token}`;

  const res = await fetch(`${API_BASE}/admin/products/${productId}/images/${imageId}`, {
    method: 'DELETE',
    headers
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'admin');
    throw new Error(errData.error || 'Failed to delete image');
  }
  return await res.json();
}

export async function reorderProductImages(productId, orderArray, token) {
  const headers = { 'Content-Type': 'application/json' };
  if (token) headers['Authorization'] = `Bearer ${token}`;

  const res = await fetch(`${API_BASE}/admin/products/${productId}/images/order`, {
    method: 'PUT',
    headers,
    body: JSON.stringify({ order: orderArray })
  });
  if (!res.ok) {
    const errData = await res.json().catch(() => ({}));
    handleAuthFailure(res.status, 'admin');
    throw new Error(errData.error || 'Failed to reorder images');
  }
  const data = await res.json();
  return Array.isArray(data) ? data.map(i => ({...i, url: resolveAssetUrl(i.url)})) : data;
}
