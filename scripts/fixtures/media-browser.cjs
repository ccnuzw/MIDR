const assert = require('node:assert/strict');
const { mkdir } = require('node:fs/promises');
const { join } = require('node:path');
const { chromium } = require('playwright');

const origin = process.argv[2];
const evidence = process.env.MIDR_MEDIA_EVIDENCE_DIR;

async function screenshot(page, name) {
  if (!evidence) return;
  await mkdir(evidence, { recursive: true });
  await page.screenshot({ path: join(evidence, `${name}.png`), animations: 'disabled' });
}

async function submitTask(page, section, model, label, prompt) {
  await section.getByRole('combobox', { name: '异步模型' }).selectOption(model);
  await section.getByLabel(`${label}提示词`).fill(prompt);
  const [response] = await Promise.all([
    page.waitForResponse((reply) => new URL(reply.url()).pathname === '/api/v1/media/tasks' && reply.request().method() === 'POST'),
    section.getByRole('button', { name: `提交${label}任务` }).click(),
  ]);
  assert.equal(response.status(), 202);
  const { id } = await response.json();
  assert.match(id, /^[0-9a-f-]{36}$/);
  return section.locator(`[data-task-id="${id}"]`);
}

async function verify() {
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  try {
    for (const profile of [
      { name: 'desktop', viewport: { width: 1280, height: 900 }, model: 'mock-image' },
      { name: 'mobile', viewport: { width: 390, height: 844 }, model: 'doubao-audio' },
    ]) {
      const context = await browser.newContext({ viewport: profile.viewport, acceptDownloads: true });
      const page = await context.newPage();
      page.setDefaultTimeout(7000);
      await page.goto(`${origin}/media`);
      await page.getByRole('button', { name: /进入工作区/ }).click();
      await page.locator('input[type=email]').fill('owner@example.test');
      await page.locator('input[type=password]').fill('midr smoke passphrase');
      await page.getByRole('button', { name: /^登录 →$/ }).click();
      await page.getByRole('heading', { name: '媒体资产' }).waitFor();
      if (profile.name === 'mobile') await page.getByRole('button', { name: '切换到浅色主题' }).click();
      await page.getByRole('combobox', { name: '模型', exact: true }).selectOption(profile.model);
      await page.getByLabel('提示词', { exact: true }).fill('本地验收使用的合成媒体');
      await page.getByRole('button', { name: '生成', exact: true }).click();
      const preview = page.getByRole('dialog', { name: '预览资产' });
      await preview.waitFor();
      if (profile.name === 'desktop') {
        await page.waitForFunction(() => document.querySelector('dialog img')?.naturalWidth > 0);
      } else {
        await page.waitForFunction(() => document.querySelector('dialog audio')?.readyState >= 1);
      }
      await screenshot(page, `media-${profile.name}`);
      const download = page.waitForEvent('download');
      await preview.getByRole('link', { name: '下载原文件' }).click();
      const file = await download;
      assert.match(file.suggestedFilename(), profile.name === 'desktop' ? /\.png$/ : /\.mp3$/);
      assert.equal(await file.failure(), null);
      await page.keyboard.press('Escape');
      await preview.waitFor({ state: 'hidden' });
      const asyncSection = page.getByRole('region', { name: '异步媒体任务' });
      const taskDialog = page.getByRole('dialog', { name: '预览任务结果' });
      const newOutput = profile.name === 'desktop'
        ? { model: 'sunoapi-music', label: '音乐', extension: /\.mp3$/ }
        : { model: 'sunoapi-lyrics', label: '歌词', extension: /\.txt$/ };
      const newTask = await submitTask(page, asyncSection, newOutput.model, newOutput.label, 'browser music and lyrics');
      await newTask.getByText('已完成', { exact: false }).waitFor({ timeout: 15000 });
      const previewNewTask = newTask.getByRole('button', { name: '预览任务结果' });
      await previewNewTask.focus();
      await page.keyboard.press('Enter');
      await taskDialog.waitFor();
      if (newOutput.label === '音乐') {
        await page.waitForFunction(() => document.querySelector('dialog audio')?.readyState >= 1);
      } else {
        await taskDialog.getByText('第一行 <b>', { exact: false }).waitFor();
        assert.equal(await taskDialog.locator('pre b').count(), 0);
        await taskDialog.locator('pre').focus();
      }
      await screenshot(page, `async-${newOutput.model}-${profile.name}`);
      await page.keyboard.press('Escape');
      await taskDialog.waitFor({ state: 'hidden' });
      assert.equal(await previewNewTask.evaluate((button) => button === document.activeElement), true);
      const newDownload = page.waitForEvent('download');
      await newTask.getByRole('link', { name: '下载任务结果' }).click();
      const newFile = await newDownload;
      assert.match(newFile.suggestedFilename(), newOutput.extension);
      assert.equal(await newFile.failure(), null);
      const item = page.getByRole('listitem').filter({ has: page.getByText(profile.model, { exact: true }) });
      const deleteButton = item.getByRole('button', { name: '删除资产' });
      await deleteButton.focus();
      await page.keyboard.press('Enter');
      const confirmation = page.getByRole('dialog', { name: '删除媒体资产' });
      await confirmation.waitFor();
      await page.keyboard.press('Escape');
      await confirmation.waitFor({ state: 'hidden' });
      assert.equal(await deleteButton.evaluate((button) => button === document.activeElement), true);
      await page.keyboard.press('Enter');
      await confirmation.getByRole('button', { name: '确认删除' }).click();
      await item.waitFor({ state: 'hidden' });
      const asyncModel = profile.name === 'desktop' ? 'mock-async-image' : 'alibaba-image';
      const completed = await submitTask(page, asyncSection, asyncModel, '图片', 'browser picture');
      await completed.getByText('已完成', { exact: false }).waitFor({ timeout: 15000 });
      const previewTask = completed.getByRole('button', { name: '预览任务结果' });
      await previewTask.focus();
      await page.keyboard.press('Enter');
      await taskDialog.waitFor();
      await page.waitForFunction(() => document.querySelector('dialog img')?.naturalWidth > 0);
      await screenshot(page, `async-media-${profile.name}`);
      await page.keyboard.press('Escape');
      await taskDialog.waitFor({ state: 'hidden' });
      assert.equal(await previewTask.evaluate((button) => button === document.activeElement), true);
      const resultDownload = page.waitForEvent('download');
      await completed.getByRole('link', { name: '下载任务结果' }).click();
      const resultFile = await resultDownload;
      assert.match(resultFile.suggestedFilename(), /\.png$/);
      assert.equal(await resultFile.failure(), null);
      const videoTask = await submitTask(page, asyncSection, 'alibaba-video', '视频', 'browser video');
      await videoTask.getByText('已完成', { exact: false }).waitFor({ timeout: 15000 });
      const previewVideo = videoTask.getByRole('button', { name: '预览任务结果' });
      await previewVideo.focus();
      await page.keyboard.press('Enter');
      await taskDialog.waitFor();
      const player = taskDialog.locator('video');
      await page.waitForFunction(() => document.querySelector('dialog video')?.readyState >= 2);
      await player.evaluate((element) => element.play());
      await page.waitForFunction(() => document.querySelector('dialog video')?.currentTime > 0);
      await player.evaluate((element) => element.pause());
      await screenshot(page, `async-video-${profile.name}`);
      await page.keyboard.press('Escape');
      await taskDialog.waitFor({ state: 'hidden' });
      assert.equal(await previewVideo.evaluate((button) => button === document.activeElement), true);
      const videoDownload = page.waitForEvent('download');
      await videoTask.getByRole('link', { name: '下载任务结果' }).click();
      const videoFile = await videoDownload;
      assert.match(videoFile.suggestedFilename(), /\.mp4$/);
      assert.equal(await videoFile.failure(), null);
      await page.reload();
      const videoAsset = page.getByRole('listitem').filter({ hasText: 'video/mp4' }).first();
      await videoAsset.getByRole('button', { name: '预览资产' }).click();
      await page.waitForFunction(() => document.querySelector('dialog video')?.readyState >= 2);
      await page.keyboard.press('Escape');
      await preview.waitFor({ state: 'hidden' });
      const pendingTask = await submitTask(page, asyncSection, 'alibaba-video', '视频', 'browser cancel');
      const cancellable = pendingTask.getByRole('button', { name: '取消任务' });
      await cancellable.focus();
      await page.keyboard.press('Enter');
      await asyncSection.getByRole('status').filter({ hasText: '任务已取消。' }).waitFor();
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
      await context.close();
    }
    console.log('Chrome 桌面深色与窄屏浅色的媒体生成、预览、下载及键盘删除检查通过。');
    console.log('Chrome 桌面深色与窄屏浅色的异步图片和视频提交、授权预览下载及键盘取消检查通过。');
    console.log('Chrome 桌面音乐播放控件与窄屏歌词纯文本、下载和键盘焦点检查通过。');
  } finally {
    await browser.close();
  }
}

verify().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
