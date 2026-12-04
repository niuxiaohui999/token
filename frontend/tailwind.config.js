/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,js,ts,jsx,tsx}'],
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        // 主色调 - 矢量星河品牌蓝（官网 slxhbj）
        primary: {
          50: '#eef4ff',
          100: '#dbe6fe',
          200: '#bfd2fd',
          300: '#93b6f9',
          400: '#6a94f4',
          500: '#4f86f0',
          600: '#3a6be2',
          700: '#2b54cc',
          800: '#2546a3',
          900: '#223d80',
          950: '#15264d'
        },
        // 品牌色 - 深海军蓝 / 墨蓝 / 星河青
        brand: {
          navy: '#060a1c',
          navyhi: '#0b1130',
          ink: '#e9efff',
          inksoft: '#b9c8ea',
          blue: '#4f86f0',
          bluedeep: '#2456c8',
          cyan: '#46c2d4'
        },
        // 辅助色 - 深蓝灰
        accent: {
          50: '#f8fafc',
          100: '#f1f5f9',
          200: '#e2e8f0',
          300: '#cbd5e1',
          400: '#94a3b8',
          500: '#64748b',
          600: '#475569',
          700: '#334155',
          800: '#1e293b',
          900: '#0f172a',
          950: '#020617'
        },
        // 深色模式背景
        dark: {
          50: '#f5f7fd',
          100: '#ebf0f9',
          200: '#d9e2f2',
          300: '#b7c6e0',
          400: '#8fa4c8',
          500: '#6b82ab',
          600: '#4d6187',
          700: '#33456a',
          800: '#1a2540',
          900: '#0b1130',
          950: '#060a1c'
        }
      },
      fontFamily: {
        display: [
          'NeueMachina',
          'PingFang SC',
          'HarmonyOS Sans SC',
          'Noto Sans SC',
          'Microsoft YaHei',
          'sans-serif'
        ],
        sans: [
          'system-ui',
          '-apple-system',
          'BlinkMacSystemFont',
          'Segoe UI',
          'Roboto',
          'Helvetica Neue',
          'Arial',
          'PingFang SC',
          'Hiragino Sans GB',
          'Microsoft YaHei',
          'sans-serif'
        ],
        mono: ['ui-monospace', 'SFMono-Regular', 'Menlo', 'Monaco', 'Consolas', 'monospace']
      },
      boxShadow: {
        glass: '0 8px 32px rgba(0, 0, 0, 0.08)',
        'glass-sm': '0 4px 16px rgba(0, 0, 0, 0.06)',
        glow: '0 0 20px rgba(79, 134, 240, 0.25)',
        'glow-lg': '0 0 40px rgba(79, 134, 240, 0.35)',
        card: '0 1px 3px rgba(0, 0, 0, 0.04), 0 1px 2px rgba(0, 0, 0, 0.06)',
        'card-hover': '0 10px 40px rgba(0, 0, 0, 0.08)',
        'inner-glow': 'inset 0 1px 0 rgba(255, 255, 255, 0.1)'
      },
      backgroundImage: {
        'gradient-radial': 'radial-gradient(var(--tw-gradient-stops))',
        'gradient-primary': 'linear-gradient(135deg, #4f86f0 0%, #2456c8 100%)',
        'gradient-dark': 'linear-gradient(135deg, #0b1130 0%, #060a1c 100%)',
        'gradient-brand-hero': 'linear-gradient(165deg, #0a1130 0%, #060a1c 52%, #03050e 100%)',
        'gradient-brand-cyan': 'linear-gradient(135deg, #46c2d4 0%, #2456c8 100%)',
        'gradient-glass':
          'linear-gradient(135deg, rgba(255,255,255,0.1) 0%, rgba(255,255,255,0.05) 100%)',
        'mesh-gradient':
          'radial-gradient(at 40% 20%, rgba(79, 134, 240, 0.12) 0px, transparent 50%), radial-gradient(at 80% 0%, rgba(70, 194, 212, 0.08) 0px, transparent 50%), radial-gradient(at 0% 50%, rgba(79, 134, 240, 0.08) 0px, transparent 50%)'
      },
      animation: {
        'fade-in': 'fadeIn 0.3s ease-out',
        'slide-up': 'slideUp 0.3s ease-out',
        'slide-down': 'slideDown 0.3s ease-out',
        'slide-in-right': 'slideInRight 0.3s ease-out',
        'scale-in': 'scaleIn 0.2s ease-out',
        'pulse-slow': 'pulse 3s cubic-bezier(0.4, 0, 0.6, 1) infinite',
        shimmer: 'shimmer 2s linear infinite',
        glow: 'glow 2s ease-in-out infinite alternate'
      },
      keyframes: {
        fadeIn: {
          '0%': { opacity: '0' },
          '100%': { opacity: '1' }
        },
        slideUp: {
          '0%': { opacity: '0', transform: 'translateY(10px)' },
          '100%': { opacity: '1', transform: 'translateY(0)' }
        },
        slideDown: {
          '0%': { opacity: '0', transform: 'translateY(-10px)' },
          '100%': { opacity: '1', transform: 'translateY(0)' }
        },
        slideInRight: {
          '0%': { opacity: '0', transform: 'translateX(20px)' },
          '100%': { opacity: '1', transform: 'translateX(0)' }
        },
        scaleIn: {
          '0%': { opacity: '0', transform: 'scale(0.95)' },
          '100%': { opacity: '1', transform: 'scale(1)' }
        },
        shimmer: {
          '0%': { backgroundPosition: '-200% 0' },
          '100%': { backgroundPosition: '200% 0' }
        },
        glow: {
          '0%': { boxShadow: '0 0 20px rgba(20, 184, 166, 0.25)' },
          '100%': { boxShadow: '0 0 30px rgba(20, 184, 166, 0.4)' }
        }
      },
      backdropBlur: {
        xs: '2px'
      },
      borderRadius: {
        '4xl': '2rem'
      }
    }
  },
  plugins: []
}
