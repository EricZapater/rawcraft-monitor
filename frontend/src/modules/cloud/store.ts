import { create } from 'zustand';
import { AxiosError } from 'axios';
import {
  cloudApi,
  type CloudProvider,
  type CreateProviderRequest,
  type UpdateProviderRequest,
} from './api';

interface ApiErrorShape {
  error?: string;
  message?: string;
}

export interface CloudState {
  providers: CloudProvider[];
  loading: boolean;
  refreshingIds: Record<string, boolean>;
  error: string | null;

  fetchProviders: () => Promise<void>;
  createProvider: (payload: CreateProviderRequest) => Promise<CloudProvider>;
  updateProvider: (id: string, payload: UpdateProviderRequest) => Promise<CloudProvider>;
  deleteProvider: (id: string, confirm: boolean) => Promise<void>;
  refreshProvider: (id: string) => Promise<CloudProvider>;
  clearError: () => void;
}

function extractCloudError(err: unknown, fallback: string): string {
  if (err instanceof AxiosError) {
    const data = err.response?.data as ApiErrorShape | undefined;
    if (data?.message) return data.message;
  }
  if (err instanceof Error) return err.message;
  return fallback;
}

export const useCloudStore = create<CloudState>((set) => ({
  providers: [],
  loading: false,
  refreshingIds: {},
  error: null,

  clearError: () => set({ error: null }),

  fetchProviders: async () => {
    set({ loading: true, error: null });
    try {
      const items = await cloudApi.listProviders();
      set({ providers: items, loading: false });
    } catch (err: unknown) {
      set({
        loading: false,
        error: extractCloudError(err, 'No s’han pogut carregar els proveïdors cloud.'),
      });
    }
  },

  createProvider: async (payload: CreateProviderRequest) => {
    set({ error: null });
    try {
      const created = await cloudApi.createProvider(payload);
      set((state) => ({ providers: [...state.providers, created] }));
      return created;
    } catch (err: unknown) {
      const msg = extractCloudError(err, 'No s’ha pogut crear el proveïdor cloud.');
      set({ error: msg });
      throw new Error(msg);
    }
  },

  updateProvider: async (id: string, payload: UpdateProviderRequest) => {
    set({ error: null });
    try {
      const updated = await cloudApi.updateProvider(id, payload);
      set((state) => ({
        providers: state.providers.map((p) => (p.id === id ? updated : p)),
      }));
      return updated;
    } catch (err: unknown) {
      const msg = extractCloudError(err, 'No s’ha pogut actualitzar el proveïdor cloud.');
      set({ error: msg });
      throw new Error(msg);
    }
  },

  deleteProvider: async (id: string, confirm: boolean) => {
    set({ error: null });
    try {
      await cloudApi.deleteProvider(id, confirm);
      set((state) => ({
        providers: state.providers.filter((p) => p.id !== id),
      }));
    } catch (err: unknown) {
      const msg = extractCloudError(err, 'No s’ha pogut eliminar el proveïdor cloud.');
      set({ error: msg });
      throw new Error(msg);
    }
  },

  refreshProvider: async (id: string) => {
    set((state) => ({
      refreshingIds: { ...state.refreshingIds, [id]: true },
      error: null,
    }));
    try {
      const updated = await cloudApi.refreshProvider(id);
      set((state) => ({
        providers: state.providers.map((p) => (p.id === id ? updated : p)),
        refreshingIds: { ...state.refreshingIds, [id]: false },
      }));
      return updated;
    } catch (err: unknown) {
      const msg = extractCloudError(err, 'Error consultant les dades actualitzades del proveïdor cloud.');
      set((state) => ({
        refreshingIds: { ...state.refreshingIds, [id]: false },
        error: msg,
      }));
      throw new Error(msg);
    }
  },
}));
