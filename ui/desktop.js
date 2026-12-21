(function () {
    'use strict';
    Ext.ns('SYNO.SDS.HomeTaskManager');
    const app = SYNO.SDS.HomeTaskManager;
    app.Application = Ext.extend(SYNO.SDS.AppInstance, {appWindowName: 'SYNO.SDS.HomeTaskManager.Window'});
    app.Window = Ext.extend(SYNO.SDS.AppWindow, {
        constructor: function (options) {
            this.appInstance = options.appInstance;
            const language = SYNO.SDS.Session?.lang || '';
            const frame = {
                tag: 'iframe', title: language === 'rus' ? 'Диспетчер задач' : 'Task Manager',
                src: '/webman/3rdparty/TaskManager/index.html?v=@VERSION@&lang=' + encodeURIComponent(language),
                style: 'border:0;width:100%;height:100%;display:block;background:white'
            };
            const config = Ext.apply({
                layout: 'fit', showHelp: false, maximizable: true, resizable: true,
                width: Math.min(1150, window.innerWidth - 36), height: Math.min(800, window.innerHeight - 80),
                minWidth: 480, minHeight: 420, border: false,
                items: [new Ext.Panel({border: false, html: frame})]
            }, options);
            app.Window.superclass.constructor.call(this, config);
        },
        ghost: function () {
            const iframe = this.el.dom.querySelector('iframe');
            if (iframe == null) return app.Window.superclass.ghost.apply(this, arguments);
            this.dragFrame = iframe;
            iframe.style.pointerEvents = 'none';
            return this.el;
        },
        unghost: function () {
            if (this.dragFrame == null) return app.Window.superclass.unghost.apply(this, arguments);
            this.dragFrame.style.pointerEvents = '';
            this.dragFrame = null;
            this.setPosition(this.el.getLeft(true), this.el.getTop(true));
        }
    });
})();
