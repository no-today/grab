module: internal/screen/
level: L2
parent: /CLAUDE.md
members:
  screen.go: Read 读出画面文字轨：较长且画面切换稀疏时取切换处的帧，否则均匀采样（3 分钟内每秒一帧，至多 300 帧；间隔短时 frame.Sample 顺序解码，长时逐帧定位）；帧长边 1600 交 ocr 识字，逐帧结果缓存为 .ocr.json；缓存每行文字与中心位置；clean 略去碎片、口播念过的行（拉丁文字按词、汉字按两字一组比较）与密集采样（≤2 秒一帧）时不在相邻帧原位再现的行（实物上的字），常驻文字（标题、台标）列一次，相邻帧相同文字合并
