// Rebuild the two small, offline backdrops when the launcher's artwork changes.
// Run from the repository root with the project's existing browser QA setup.
const fs = require('node:fs');
const { chromium } = require('../.tools/qa/node_modules/playwright-core');

async function generate() {
    const browser = await chromium.launch({ channel: 'chrome', headless: true, args: ['--disable-background-networking'] });
    try {
        const page = await browser.newPage({ viewport: {width: 512, height: 342}, deviceScaleFactor: 2 });
        await page.route('**/*', route => route.abort());
        fs.mkdirSync('scripts/update/art', {recursive:true});
        const logo = fs.readFileSync('music-party-web/public/icons/listen-together.svg', 'utf8');
        for (const mode of ['dawn', 'night']) {
            const coast = fs.readFileSync('music-party-web/src/assets/coast/coast-' + mode + '.png').toString('base64');
            const dark = mode === 'night';
            await page.setContent(`<style>
              body{margin:0;color:${dark?'#fffaff':'#1c233a'};font:600 17px "Segoe UI",sans-serif}
              img{position:absolute;inset:0;object-fit:fill;width:100%;height:100%;z-index:-1}
              header{display:flex;align-items:center;gap:8px;position:absolute;left:22px;top:18px;letter-spacing:-.5px}
              svg{width:26px;height:26px}
              span{font:600 11px "Microsoft YaHei UI";letter-spacing:0;border-radius:16px;padding:3px 8px;
                color:${dark?'#ffb199':'#aa4633'};background:${dark?'#ff856922':'#f773561e'}}
            </style><img src="data:image/png;base64,${coast}"><header>${logo}ListenTogether<span>软件更新</span></header>`);
            await page.evaluate(() => Promise.all([document.images[0].decode(),document.fonts.ready]));
            await page.screenshot({path:'scripts/update/art/'+mode+'.jpg',type:'jpeg',quality:95});
        }
    } finally { await browser.close(); }
}
generate().catch(err=>{console.error(err);process.exitCode=1;});
