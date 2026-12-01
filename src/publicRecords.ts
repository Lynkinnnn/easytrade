export type PublicRecord = {
  symbols: string[]
  published: string
  author: string
  kind: string
  description: string
  links: { label: string; url: string }[]
}

// Dates are publication dates in the US. Prices refer to the original disclosure.
export const publicRecords: PublicRecord[] = [
  {
    symbols: ['NVDA'],
    published: '2026-11-19',
    author: 'Aswath Damodaran',
    kind: '本人披露挂单',
    description:
      '作者披露，当时在每股约 140 美元挂了限价买单。这个价格来自他的估值和安全边际假设。该文未披露成交。',
    links: [
      {
        label: '作者原文',
        url: 'https://aswathdamodaran.blogspot.com/2026/11/the-cost-of-human-frailty-nvidias.html?m=1',
      },
    ],
  },
  {
    symbols: ['AMD'],
    published: '2026-11-18',
    author: '苏姿丰（Lisa Su）',
    kind: '高管申报卖出',
    description:
      '11 月 16 日分批卖出 70,000 股 AMD 普通股。Form 4 脚注说明，这些交易按 2026 年 6 月 8 日订立的 10b5-1 计划执行。',
    links: [
      {
        label: 'SEC · Form 4',
        url: 'https://www.sec.gov/Archives/edgar/data/2488/000000248826000213/xslF345X06/wk-form4_1795036763.xml',
      },
    ],
  },
  {
    symbols: ['AAPL', 'GOOGL'],
    published: '2026-11-16',
    author: '伯克希尔·哈撒韦',
    kind: '机构季度持仓',
    description:
      '截至 9 月 30 日，申报持有苹果 227,917,808 股、Alphabet A 类股 78,791,167 股。逐项加总后，两项期末股数均与 6 月 30 日相同。两张快照无法还原季内成交时间及成本。',
    links: [
      {
        label: 'SEC · 三季度 13F',
        url: 'https://www.sec.gov/Archives/edgar/data/1067983/000119312526463399/xslForm13F_X02/60471.xml',
      },
      {
        label: 'SEC · 二季度 13F',
        url: 'https://www.sec.gov/Archives/edgar/data/1067983/000119312526352200/xslForm13F_X02/56757.xml',
      },
    ],
  },
  {
    symbols: ['TSLA'],
    published: '2025-09-15',
    author: '埃隆·马斯克',
    kind: '高管申报买入',
    description:
      '2025 年 9 月 12 日通过信托分批买入 2,568,732 股特斯拉普通股。Form 4 脚注列出的实际成交范围为每股 371.38 至 396.54 美元。',
    links: [
      {
        label: 'SEC · Form 4',
        url: 'https://www.sec.gov/Archives/edgar/data/1318605/000110465925089693/xslF345X05/tm2526050-1_4seq1.xml',
      },
    ],
  },
  {
    symbols: ['NVDA'],
    published: '2023-06-23',
    author: 'Aswath Damodaran',
    kind: '本人自述减持',
    description:
      '作者当时写明，已卖出自己英伟达持仓的一半，保留另一半。原文披露了持仓比例变化，未给出逐笔成交价。',
    links: [
      {
        label: '作者原文 · 纽约大学讲稿第 25 页',
        url: 'https://pages.stern.nyu.edu/~adamodar/pdfiles/blog/NVIDIA2023.pdf#page=25',
      },
    ],
  },
]
