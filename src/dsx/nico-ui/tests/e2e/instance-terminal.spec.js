// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
const {test,expect}=require('./fixtures/nico-api');
const {openMockNICo,navigateTo,resource}=require('./support/ui');
test('NICo instance details contain no DANTE terminal even with legacy runtime settings',async({page,nicoApi})=>{
 nicoApi.instanceTerminalEnabled=true;await openMockNICo(page,nicoApi,'tenant');await navigateTo(page,'instances');await resource(page,'instance','instance-a').click();await expect(page.getByRole('button',{name:'Open SSH terminal'})).toHaveCount(0);await expect(page.locator('script[src*=instance-terminal]')).toHaveCount(0);
});
