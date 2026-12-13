// The delivery policies a project can preselect when an execution is accepted.
import type {DeliveryPolicyValue} from "../types";

export const deliveryPolicies:{value:DeliveryPolicyValue;label:string}[]=[
 {value:"KEEP_ISOLATED",label:"Keep isolated"},
 {value:"EXPORT_PATCHES",label:"Export patches"},
 {value:"LOCAL_COMMITS",label:"Local commits"},
 {value:"PULL_REQUESTS",label:"Pull requests"},
];
