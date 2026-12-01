<script setup lang="ts">
import { computed, ref } from 'vue'
import { publicRecords } from './publicRecords'
const props = defineProps<{ symbol: string; before?: string }>()
const all = ref(false)
const visible = computed(() =>
  publicRecords.filter(
    (record) =>
      (!props.before || record.published < props.before) &&
      ((!props.before && all.value) || record.symbols.includes(props.symbol)),
  ),
)
</script>
<template>
  <section
    class="panel records"
    aria-label="公开操作与持仓"
    id="public-records"
  >
    <div class="panelhead">
      <h2>公开操作与持仓</h2>
      <div class="scope" v-if="!before" aria-label="记录范围">
        <button :aria-pressed="!all" @click="all = false">{{ symbol }}</button>
        <button :aria-pressed="all" @click="all = true">全部标的</button>
      </div>
    </div>
    <p class="asof">
      {{
        before
          ? '仅展示复盘日前已公开的记录。'
          : '按披露日期排列 · 人工核对至 2026-12-01'
      }}
    </p>
    <ol v-if="visible.length">
      <li v-for="r in visible" :key="r.author + r.published">
        <div class="record-head">
          <strong>{{ r.author }}</strong
          ><span>{{ r.kind }}</span>
        </div>
        <small
          >{{ r.symbols.join(' / ') }} · 披露于
          <time :datetime="r.published">{{ r.published }}</time></small
        >
        <p>{{ r.description }}</p>
        <a
          v-for="s in r.links"
          :key="s.url"
          :href="s.url"
          target="_blank"
          rel="noopener noreferrer"
          >{{ s.label }} ↗</a
        >
      </li>
    </ol>
    <p v-else class="empty-record">
      {{
        before
          ? '截至该复盘日前，尚无本标的已收录记录。'
          : '尚未收录 ' + symbol + ' 的公开记录，可切换到「全部标的」。'
      }}
    </p>
  </section>
</template>
<style scoped>
.records {
  margin-top: 14px;
}
.records .panelhead {
  flex-wrap: wrap;
}
.scope {
  display: flex;
  gap: 4px;
}
.scope button {
  padding: 3px 9px;
  font-size: 0.78rem;
}
.scope button[aria-pressed='true'] {
  color: var(--green);
  background: #edf5ee;
}
ol {
  list-style: none;
  margin: 0;
  padding: 0 16px 6px;
}
li {
  padding: 10px 0;
  border-top: 1px solid var(--line);
}
.asof,
.empty-record {
  padding: 9px 16px;
  color: var(--muted);
  font-size: 0.8rem;
}
.empty-record {
  padding-top: 0;
}
.record-head {
  display: flex;
  align-items: baseline;
  gap: 8px;
  flex-wrap: wrap;
}
.record-head span {
  color: #66532c;
  font-size: 0.77rem;
}
li p {
  margin: 5px 0;
  font-size: 0.86rem;
  line-height: 1.55;
}
li a {
  margin-right: 14px;
  font-size: 0.8rem;
}
</style>
